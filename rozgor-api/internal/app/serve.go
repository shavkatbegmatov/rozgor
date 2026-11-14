package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"
)

// Serve runs srv on ln until ctx is done and then shuts down gracefully: the
// listener closes at once, requests in flight get up to grace to finish, and
// only after that are remaining connections forced closed.
//
// Request contexts are deliberately NOT derived from ctx (srv.BaseContext is
// left alone): a shutdown signal must not cancel requests that are allowed to
// finish. Serve returns after the server has fully stopped, so the caller can
// release what handlers use (bot drain, background jobs, then the pool).
func Serve(ctx context.Context, srv *http.Server, ln net.Listener, grace time.Duration) error {
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()

	select {
	case err := <-errc:
		return err // failed to serve; nothing in flight to wait for
	case <-ctx.Done():
	}

	shCtx, cancel := context.WithTimeout(context.Background(), grace)
	defer cancel()
	err := srv.Shutdown(shCtx)
	if err != nil {
		// Grace period exceeded: cut the stragglers off (cancels their contexts).
		_ = srv.Close()
		err = fmt.Errorf("graceful shutdown: %w", err)
	}
	if serveErr := <-errc; !errors.Is(serveErr, http.ErrServerClosed) && err == nil {
		err = serveErr
	}
	return err
}
