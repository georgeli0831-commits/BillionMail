package cmd

import (
	"billionmail-core/internal/service/okwhip/sourcingai"
	"context"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gogf/gf/v2/frame/g"
)

func startSourcingAI(ctx context.Context) (func(), error) {
	if !sourcingai.Enabled() {
		return func() {}, nil
	}
	child, stopSignals := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	runtime, err := sourcingai.StartRuntime(child, sourcingai.NewStore(g.DB()))
	if err != nil {
		stopSignals()
		return nil, err
	}
	return func() {
		stopSignals()
		stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if runtime.Stop(stop) != nil {
			g.Log().Error(ctx, "U5: research worker shutdown timed out")
		}
	}, nil
}
