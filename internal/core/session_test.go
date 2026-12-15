package core

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type sessionTransport func(*http.Request) (*http.Response, error)

func (f sessionTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestSessionHandoff(t *testing.T) {
	first := New(t.TempDir())
	next := New(first.Dir)
	ctx := context.Background()
	if err := first.BeginSession(ctx); err != nil {
		t.Fatal(err)
	}
	defer first.Shutdown(nil)
	first.daemon = true
	checking, finish := make(chan struct{}), make(chan struct{})
	first.http.Transport = sessionTransport(func(r *http.Request) (*http.Response, error) {
		body := ""
		switch r.Method {
		case http.MethodPut:
			var req struct{ Payload string }
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Payload != "mixed-port: 0" || r.URL.Query().Get("force") != "true" {
				t.Errorf("bad idle config: %+v %v", req, err)
			}
		case http.MethodGet:
			close(checking)
			<-finish
			body = `{"mixed-port":0,"tun":{"enable":false}}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	done := make(chan error, 1)
	go func() { done <- first.Shutdown([]byte("mixed-port: 0")) }()
	select {
	case <-checking:
	case err := <-done:
		t.Fatalf("missing idle verification: %v", err)
	case <-time.After(time.Second):
		t.Fatal("shutdown stalled")
	}
	timeout, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
	defer cancel()
	err := next.BeginSession(timeout)
	close(finish)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a live instance must retain the lease: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := next.BeginSession(ctx); err != nil {
		t.Fatal(err)
	}
	defer next.Shutdown(nil)
	for _, err := range []error{first.Start(ctx), first.Attach(ctx, "", ""), first.Reload(ctx, nil)} {
		if !errors.Is(err, ErrClosing) {
			t.Fatalf("late restart or config write: %v", err)
		}
	}
}

func TestShutdownDetectsActiveListeners(t *testing.T) {
	for _, cfg := range []string{`{"mixed-port":7890}`, `{"mixed-port":0,"tun":{"enable":true}}`, `{"mixed-port":0,"socks-port":1080}`, `{}`} {
		c := New(t.TempDir())
		c.daemon = true
		c.http.Transport = sessionTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(cfg))}, nil
		})
		if err := c.Shutdown(nil); err == nil {
			t.Errorf("accepted non-idle response %s", cfg)
		}
	}
}
