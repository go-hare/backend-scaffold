package boot

import (
	"context"
	"errors"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/app/server/registry"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func SignalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

func ContextExitSignal(ctx context.Context) func() <-chan error {
	exit := make(chan error)
	go func() { <-ctx.Done(); close(exit) }()
	return func() <-chan error { return exit }
}

func RunHertz(ctx context.Context, h *server.Hertz) (result error) {
	defer h.Close()
	if ctx.Err() != nil {
		return nil
	}
	if opts := h.GetOptions(); opts.Registry != nil {
		defer func() { result = errors.Join(result, opts.Registry.Deregister(opts.RegistryInfo)) }()
	}
	done := make(chan error, 1)
	go func() { done <- h.Run() }()
	startup := time.NewTicker(time.Millisecond)
	defer startup.Stop()
	for !h.IsRunning() {
		select {
		case err := <-done:
			return err
		case <-startup.C:
		}
	}
	if opts := h.GetOptions(); ctx.Err() == nil && opts.Registry != nil {
		var err error
		if contextual, ok := opts.Registry.(interface {
			RegisterContext(context.Context, *registry.Info) error
		}); ok {
			err = contextual.RegisterContext(ctx, opts.RegistryInfo)
		} else {
			err = opts.Registry.Register(opts.RegistryInfo)
		}
		if err != nil {
			closeErr := h.Close()
			return errors.Join(err, closeErr, <-done)
		}
	}
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := h.Shutdown(shutdown); err != nil {
			closeErr := h.Close()
			return errors.Join(err, closeErr, <-done)
		}
		return <-done
	}
}
