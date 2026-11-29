package sourcingai

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func TestOwnerCancelAbortsModelAndAccountsUncertainUsage(t *testing.T) {
	f := newAIFixture(t)
	ctx := context.Background()
	entered := make(chan struct{})
	cancelled := make(chan struct{})
	f.store.modelCall = func(ctx context.Context, _ modelConfig, _ modelRequest) (modelResponse, error) {
		close(entered)
		<-ctx.Done()
		close(cancelled)
		return modelResponse{}, ctx.Err()
	}
	run, err := f.store.Start(ctx, f.input("research"), f.p, f.actor("cancel-running-start"))
	if err != nil {
		t.Fatal(err)
	}
	f.startRuntime(t)
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("model did not start")
	}
	current, err := f.store.Get(ctx, run.ID, f.p)
	if err != nil {
		t.Fatal(err)
	}
	failedActor := f.actor("cancel-audit-fail")
	failedActor.AfterTx = func(context.Context, gdb.TX, any) error { return errors.New("synthetic audit failure") }
	if _, err := f.store.Cancel(ctx, run.ID, current.Version, f.p, failedActor); err == nil {
		t.Fatal("failed cancellation audit accepted")
	}
	select {
	case <-cancelled:
		t.Fatal("rolled-back cancellation stopped the job")
	default:
	}
	if _, err := f.store.Cancel(ctx, run.ID, current.Version, f.p, f.actor("cancel-running-confirmed")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("actual model context was not cancelled")
	}
	done := f.wait(t, run.ID, "cancelled")
	if !done.Budget.UsageUncertain || done.Budget.ReservedTokens == 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_evidence`) != 0 || f.count(t, `SELECT COUNT(*) FROM bm_contacts`) != 0 {
		t.Fatal("cancelled call lost budget uncertainty or wrote business rows")
	}
}

func TestRevokedLivePermissionCancelsInFlightModel(t *testing.T) {
	f := newAIFixture(t)
	ctx := context.Background()
	entered := make(chan struct{})
	cancelled := make(chan struct{})
	f.store.modelCall = func(ctx context.Context, _ modelConfig, _ modelRequest) (modelResponse, error) {
		close(entered)
		<-ctx.Done()
		close(cancelled)
		return modelResponse{}, ctx.Err()
	}
	run, err := f.store.Start(ctx, f.input("research"), f.p, f.actor("live-permission-start"))
	if err != nil {
		t.Fatal(err)
	}
	f.startRuntime(t)
	<-entered
	f.active.Store(false)
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("revocation did not cancel model")
	}
	done := f.wait(t, run.ID, "failed")
	if done.ErrorCode != "AUTHORIZATION_CHANGED" || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_evidence`) != 0 {
		t.Fatal("revoked principal retained write authority", done.ErrorCode)
	}
}

func TestMissingAndExcessUsageNeverAppliesModelFindings(t *testing.T) {
	for _, excess := range []bool{false, true} {
		t.Run(map[bool]string{false: "missing", true: "excess"}[excess], func(t *testing.T) {
			f := newAIFixture(t)
			original := f.store.modelCall
			f.store.modelCall = func(ctx context.Context, config modelConfig, request modelRequest) (modelResponse, error) {
				response, err := original(ctx, config, request)
				if excess {
					response.Input = 2000000
					response.Total = response.Input + response.Output
				} else {
					response.Input = 0
					response.Output = 0
					response.Total = 0
				}
				return response, err
			}
			run, err := f.store.Start(context.Background(), f.input("research"), f.p, f.actor("usage-policy-start"))
			if err != nil {
				t.Fatal(err)
			}
			f.startRuntime(t)
			done := f.wait(t, run.ID, "partial", "failed")
			if done.ErrorCode != "USAGE_UNCERTAIN" || !done.Budget.UsageUncertain || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_evidence`) != 0 {
				t.Fatal("unaccounted model result applied")
			}
		})
	}
}
