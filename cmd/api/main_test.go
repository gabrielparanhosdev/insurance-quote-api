package main

import (
	"net/http"
	"testing"
	"time"
)

func TestNewServerBoundsEveryPhase(t *testing.T) {
	srv := newServer(":0", http.NotFoundHandler())

	for _, tt := range []struct {
		name string
		got  time.Duration
	}{
		{name: "read header", got: srv.ReadHeaderTimeout},
		{name: "read", got: srv.ReadTimeout},
		{name: "write", got: srv.WriteTimeout},
		{name: "idle", got: srv.IdleTimeout},
	} {
		if tt.got <= 0 {
			t.Errorf("expected a %s timeout, got %s", tt.name, tt.got)
		}
	}
	if srv.ReadHeaderTimeout > srv.ReadTimeout {
		t.Errorf("expected read header timeout %s within read timeout %s", srv.ReadHeaderTimeout, srv.ReadTimeout)
	}
}
