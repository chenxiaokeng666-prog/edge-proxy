package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ktrubilo9/edge-proxy/internal/proxy"
	"github.com/ktrubilo9/edge-proxy/internal/version"
)

const shutdownTimeout = 10 * time.Second

type server interface {
	Start() error
	Stop(ctx context.Context) error
}

func main() {
	if version.PrintIfRequested(os.Args[1:], os.Stdout) {
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, proxy.NewProxy(os.Getenv("CONFIG_PATH"))); err != nil {
		log.Fatal("Proxy error: ", err)
	}
}

// run serves until ctx is canceled. Start returns as soon as a shutdown begins,
// so run also waits for Stop: exiting earlier would cut off requests in progress
// and lose queued log entries.
func run(ctx context.Context, srv server) error {
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		log.Println("Shutting down proxy...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := srv.Stop(shutdownCtx); err != nil && !errors.Is(err, context.Canceled) {
			log.Printf("Shutdown error: %v", err)
		}
	}()

	if err := srv.Start(); err != nil {
		return err
	}
	<-stopped
	return nil
}
