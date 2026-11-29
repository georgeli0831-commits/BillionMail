package cmd

import (
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"context"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gogf/gf/v2/frame/g"
)

// Discovery owns a cancellable context even when the unrelated webhook worker
// is disabled. The original mail services are not started by this helper.
func startSourcingSearch(ctx context.Context) (func(), error) {
	if !sourcingsearch.Enabled() {
		return func() {}, nil
	}
	child, stopSignals := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	runtime, err := sourcingsearch.StartDiscoveryRuntime(child, sourcingsearch.NewStore(g.DB()))
	if err != nil {
		stopSignals()
		return nil, err
	}
	return func() {
		stopSignals()
		stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if runtime.Stop(stop) != nil {
			g.Log().Error(ctx, "U3b: discovery worker shutdown timed out")
		}
	}, nil
}
