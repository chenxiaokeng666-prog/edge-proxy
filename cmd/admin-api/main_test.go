package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

type response struct {
	body string
	err  error
}

// startServe runs serve with one request in progress. The request ends when
// finish is closed.
func startServe(t *testing.T, timeout time.Duration, finish <-chan struct{}) (addr string, stop context.CancelFunc, result <-chan error, pending <-chan response) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	started := make(chan struct{})
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-finish:
			_, _ = io.WriteString(w, "done")
		case <-r.Context().Done():
		}
	})}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	served := make(chan error, 1)
	go func() { served <- serve(ctx, srv, listener, timeout) }()

	addr = listener.Addr().String()
	responses := make(chan response, 1)
	go func() {
		resp, err := http.Get("http://" + addr)
		if err != nil {
			responses <- response{err: err}
			return
		}
		defer func() { _ = resp.Body.Close() }()
		body, err := io.ReadAll(resp.Body)
		responses <- response{body: string(body), err: err}
	}()
	<-started
	return addr, cancel, served, responses
}

func receive[T any](t *testing.T, what string, from <-chan T) T {
	t.Helper()
	select {
	case value := <-from:
		return value
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
		panic("unreachable")
	}
}

func TestServeLetsRunningRequestsFinish(t *testing.T) {
	finish := make(chan struct{})
	addr, stop, result, pending := startServe(t, 5*time.Second, finish)
	stop()

	// New connections are refused while the old request is still running.
	deadline := time.Now().Add(3 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", addr, time.Second)
		if err != nil {
			break
		}
		_ = conn.Close()
		if time.Now().After(deadline) {
			t.Fatal("new connections are still accepted")
		}
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case err := <-result:
		t.Fatalf("serve returned before the request finished: %v", err)
	default:
	}

	close(finish)
	if got := receive(t, "response", pending); got.err != nil || got.body != "done" {
		t.Errorf("response = %+v, want done", got)
	}
	if err := receive(t, "shutdown", result); err != nil {
		t.Errorf("normal shutdown returned %v", err)
	}
}

func TestServeStopsWaitingAfterTimeout(t *testing.T) {
	_, stop, result, pending := startServe(t, 50*time.Millisecond, nil)
	stop()

	if err := receive(t, "shutdown", result); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want deadline exceeded", err)
	}
	if got := receive(t, "response", pending); got.err == nil {
		t.Errorf("unfinished request returned %+v without an error", got)
	}
}

func TestServeReturnsServerError(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	_ = listener.Close()
	if err := serve(t.Context(), &http.Server{}, listener, time.Second); err == nil {
		t.Error("serve returned no error for a closed listener")
	}
}
