package main

import (
	"net/url"
	"testing"
)

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()

	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}

	return u
}

func TestGetNextPeerSkipsUnavailableBackends(t *testing.T) {
	pool := ServerPool{
		backends: []*Backend{
			{URL: mustURL(t, "http://backend-1"), state: BackendDown},
			{URL: mustURL(t, "http://backend-2"), state: BackendHalfOpen},
			{URL: mustURL(t, "http://backend-3"), state: BackendUp},
		},
	}

	got := pool.GetNextPeer()
	if got == nil {
		t.Fatal("expected a backend")
	}
	if got.URL.String() != "http://backend-3" {
		t.Fatalf("expected backend-3, got %s", got.URL)
	}
}

func TestGetNextPeerReturnsNilWhenNoBackendCanRoute(t *testing.T) {
	pool := ServerPool{
		backends: []*Backend{
			{URL: mustURL(t, "http://backend-1"), state: BackendDown},
			{URL: mustURL(t, "http://backend-2"), state: BackendHalfOpen},
		},
	}

	if got := pool.GetNextPeer(); got != nil {
		t.Fatalf("expected no backend, got %s", got.URL)
	}
}

func TestBackendRecoveryStateTransitions(t *testing.T) {
	backend := &Backend{URL: mustURL(t, "http://backend"), state: BackendUp}

	if !backend.StartRecovery() {
		t.Fatal("expected recovery to start")
	}
	if backend.State() != BackendHalfOpen {
		t.Fatalf("expected half-open state, got %s", backend.State())
	}
	if backend.StartRecovery() {
		t.Fatal("expected duplicate recovery start to be ignored")
	}

	backend.FinishRecovery(BackendDown)
	if backend.State() != BackendDown {
		t.Fatalf("expected down state, got %s", backend.State())
	}
	if backend.IsRecovering() {
		t.Fatal("expected recovery to be complete")
	}

	backend.SetState(BackendUp)
	if !backend.CanRoute() {
		t.Fatal("expected recovered backend to route")
	}
}
