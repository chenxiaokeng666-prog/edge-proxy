package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeServer struct {
	startErr error
	stopping chan struct{}
	finished bool
}

func (s *fakeServer) Start() error {
	if s.startErr != nil {
		return s.startErr
	}
	<-s.stopping
	return nil
}

func (s *fakeServer) Stop(context.Context) error {
	close(s.stopping)
	time.Sleep(50 * time.Millisecond)
	s.finished = true
	return nil
}

func TestRunWaitsForShutdownToFinish(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	srv := &fakeServer{stopping: make(chan struct{})}
	cancel()

	if err := run(ctx, srv); err != nil {
		t.Fatalf("run: %v", err)
	}
	if !srv.finished {
		t.Fatal("run returned before shutdown finished")
	}
}

func TestRunReturnsStartError(t *testing.T) {
	want := errors.New("port in use")
	if err := run(context.Background(), &fakeServer{startErr: want}); !errors.Is(err, want) {
		t.Fatalf("error = %v, want %v", err, want)
	}
}
