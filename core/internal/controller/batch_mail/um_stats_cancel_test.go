package batch_mail_test

import (
	v1 "billionmail-core/api/batch_mail/v1"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/console"
	"context"
	"testing"
	"time"
)

func checkUMStatsCancellation(t *testing.T, fixture *umStatsFixture, app *console.Service, principal authz.Principal) {
	t.Helper()
	lock, err := fixture.db.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback()
	if _, err = lock.Exec(`LOCK TABLE mailstat_send_mails IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	released := make(chan struct{})
	// If query cancellation regresses, release the fixture lock rather than hang.
	go func() {
		select {
		case <-released:
		case <-time.After(2 * time.Second):
			_ = lock.Rollback()
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err = app.TaskOverview(ctx, principal, &v1.TaskOverviewReq{StartTime: 100, EndTime: 200})
	elapsed := time.Since(started)
	close(released)
	_ = lock.Rollback()
	if err == nil || ctx.Err() != context.DeadlineExceeded || elapsed > time.Second {
		t.Fatalf("blocked query ignored parent cancellation: elapsed=%v ctx=%v error=%v", elapsed, ctx.Err(), err)
	}
	if result, err := app.TaskOverview(context.Background(), principal, &v1.TaskOverviewReq{StartTime: 100, EndTime: 200}); err != nil || result.Data.Sends != 4 {
		t.Fatalf("query failed to recover after cancellation/unlock: %+v %v", result, err)
	}
}
