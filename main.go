package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	Attempts int = iota
	Retry
)

const maxAttempts = 3

type BackendState int

const (
	BackendUp BackendState = iota
	BackendHalfOpen
	BackendDown
)

func (s BackendState) String() string {
	switch s {
	case BackendUp:
		return "up"
	case BackendHalfOpen:
		return "halfopen"
	case BackendDown:
		return "down"
	default:
		return "unknown"
	}
}

var serverPool ServerPool

// Backend : a backend service
type Backend struct {
	URL          *url.URL
	state        BackendState
	recovering   bool
	mux          sync.RWMutex
	ReverseProxy *httputil.ReverseProxy
}

// ServerPool : pool of backends to route
type ServerPool struct {
	backends []*Backend
	current  uint64
}

// SetState sets the backend routing state.
func (b *Backend) SetState(state BackendState) {
	b.mux.Lock()
	b.state = state
	if state == BackendUp {
		b.recovering = false
	}
	b.mux.Unlock()
}

// State returns the current backend state.
func (b *Backend) State() BackendState {
	b.mux.RLock()
	state := b.state
	b.mux.RUnlock()

	return state
}

// CanRoute returns true when this backend can receive traffic.
func (b *Backend) CanRoute() bool {
	return b.State() == BackendUp
}

// StartRecovery moves the backend into half-open recovery if none is running.
func (b *Backend) StartRecovery() bool {
	b.mux.Lock()
	defer b.mux.Unlock()

	if b.recovering {
		return false
	}

	b.state = BackendHalfOpen
	b.recovering = true
	return true
}

// FinishRecovery records the final state of a recovery attempt.
func (b *Backend) FinishRecovery(state BackendState) {
	b.mux.Lock()
	b.state = state
	b.recovering = false
	b.mux.Unlock()
}

// IsRecovering returns true when a recovery attempt is running.
func (b *Backend) IsRecovering() bool {
	b.mux.RLock()
	recovering := b.recovering
	b.mux.RUnlock()

	return recovering
}

// AddBackend to the server pool
func (s *ServerPool) AddBackend(backend *Backend) {
	s.backends = append(s.backends, backend)
}

// MarkBackendStatus updates the backend state and starts recovery when needed.
func (s *ServerPool) MarkBackendStatus(backendUrl *url.URL, alive bool) {
	for _, b := range s.backends {
		if b.URL.String() == backendUrl.String() {
			if alive {
				b.SetState(BackendUp)
			} else if b.StartRecovery() {
				go exponentialBackoff(b)
			}
			break
		}
	}
}

func exponentialBackoff(b *Backend) {
	for i := 0; i < maxAttempts; i++ {
		time.Sleep(time.Duration(1<<uint(i)) * time.Second)
		if !b.IsRecovering() {
			return
		}

		alive := isBackendAlive(b.URL)
		if alive {
			b.FinishRecovery(BackendUp)
			return
		}
	}

	if b.IsRecovering() {
		b.FinishRecovery(BackendDown)
	}
}

// HealthCheck pings the backends and updates the status
func (s *ServerPool) HealthCheck() {
	for _, b := range s.backends {
		alive := isBackendAlive(b.URL)

		if alive {
			b.SetState(BackendUp)
		} else if b.StartRecovery() {
			go exponentialBackoff(b)
		}

		log.Printf("%s [%s]\n", b.URL, b.State())
	}
}

// NextIndex : Get next index in the backend cycle
func (s *ServerPool) NextIndex() int {
	return int(atomic.AddUint64(&s.current, uint64(1)) % uint64(len(s.backends)))
}

// GetNextPeer : returns next active peer to take a connection
func (s *ServerPool) GetNextPeer() *Backend {
	// loop entire backends to find out an Alive backend
	next := s.NextIndex()
	l := len(s.backends) + next // start from net and move a full cycle

	for i := next; i < l; i++ {
		idx := i % len(s.backends) // take an index by modding with length

		// if we have a routeable backend, use it and store if its not the original one
		if s.backends[idx].CanRoute() {
			atomic.StoreUint64(&s.current, uint64(idx))
			return s.backends[idx]
		}
	}

	return nil
}

// GetRetryFromContext : returns the attempts for a request
func GetRetryFromContext(r *http.Request) int {
	if retry, ok := r.Context().Value(Retry).(int); ok {
		return retry
	}

	return 0
}

// GetAttemptsFromContext : returns the attempts for a request
func GetAttemptsFromContext(r *http.Request) int {
	if retry, ok := r.Context().Value(Attempts).(int); ok {
		return retry
	}

	return 0
}

// isAlive checks whether a backend is Alive by establishing a TCP connection
func isBackendAlive(u *url.URL) bool {
	timeout := 2 * time.Second
	conn, err := net.DialTimeout("tcp", u.Host, timeout)
	if err != nil {
		log.Println("Site unreachable, error: ", err)
		return false
	}

	_ = conn.Close()
	return true
}

// healthCheck runs a routine for check status of the backends event 2 minutes
func healthCheck() {
	t := time.NewTicker(time.Second * 20)
	for {
		select {
		case <-t.C:
			log.Println("Starting health check...")
			serverPool.HealthCheck()
			log.Println("Health check completed")
		}
	}
}

// lb : Load balances the incoming traffic
func lb(w http.ResponseWriter, r *http.Request) {

	attempts := GetAttemptsFromContext(r)
	if attempts >= maxAttempts {
		log.Printf("%s(%s) Max attempts reached, terminating\n", r.RemoteAddr, r.URL.Path)
		http.Error(w, "Service not available", http.StatusServiceUnavailable)
		return
	}

	peer := serverPool.GetNextPeer()
	if peer != nil {
		peer.ReverseProxy.ServeHTTP(w, r)
		return
	}

	http.Error(w, "Service not available", http.StatusServiceUnavailable)
}

func main() {

	var serverList string
	var port int

	flag.StringVar(&serverList, "backends", "", "Load balanced backends, use commas to separate")
	flag.IntVar(&port, "port", 3030, "Port to serve")
	flag.Parse()

	if len(serverList) == 0 {
		log.Fatal("Please provide  one or more backends to load balance")
	}

	// parse servers
	tokens := strings.Split(serverList, ",")
	for _, tok := range tokens {
		serverUrl, err := url.Parse(tok)
		if err != nil {
			log.Fatal(err)
		}

		proxy := httputil.NewSingleHostReverseProxy(serverUrl)
		proxy.ErrorHandler = func(writer http.ResponseWriter, request *http.Request, e error) {
			log.Printf("[%s] %s\n", serverUrl.Host, e.Error())
			retries := GetRetryFromContext(request)
			if retries < maxAttempts {
				select {
				case <-time.After(10 * time.Millisecond):
					ctx := context.WithValue(request.Context(), Retry, retries+1)
					proxy.ServeHTTP(writer, request.WithContext(ctx))
				}

				return
			}

			// after 3 retires, mark this backend as down
			serverPool.MarkBackendStatus(serverUrl, false)

			// if the same request routing for few attempts with different backends, increase the count
			attempts := GetAttemptsFromContext(request)
			log.Printf("%s(%s) Attempting retry %d\n", request.RemoteAddr, request.URL.Path, attempts)
			ctx := context.WithValue(request.Context(), Attempts, attempts+1)
			lb(writer, request.WithContext(ctx))
		}

		serverPool.AddBackend(&Backend{
			URL:          serverUrl,
			state:        BackendUp,
			ReverseProxy: proxy,
		})
		log.Printf("Configured server: %s\n", serverUrl)
	}

	// create http server
	server := http.Server{
		Addr:    fmt.Sprintf(":%d", port),
		Handler: http.HandlerFunc(lb),
	}

	go healthCheck()

	log.Printf("Load Balancer started at :%d\n", port)
	if err := server.ListenAndServe(); err != nil {
		log.Fatal(err)
	}

}
