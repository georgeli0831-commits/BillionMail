package batch_mail

import (
	"context"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/mailprovider"
)

func TestKnownProviderLimitKeepsOnlyUnsentRecipientsPending(t *testing.T) {
	db := dispatchDB(t)
	dispatchExec(t, db, `INSERT INTO recipient_info(id,task_id,recipient,is_sent)
 VALUES (1,1,'finished@example.invalid',2),(2,1,'limited@example.invalid',2)`)
	results := make(chan *SendResult, 2)
	results <- &SendResult{RecipientID: 1, Success: true, MessageID: "<fixture@example.invalid>"}
	results <- &SendResult{RecipientID: 2, Error: &mailprovider.LimitError{
		Kind: "rate_limit_exceeded", RetryAt: time.Now().Add(time.Minute),
	}}
	close(results)
	if err := (&TaskExecutor{}).processSendResults(context.Background(), results); !mailprovider.IsLimit(err) {
		t.Fatalf("limit should stop this batch: %v", err)
	}
	if dispatched := dispatchState(t, db, "recipient_info", "is_sent", 1); dispatched != 1 {
		t.Fatalf("accepted recipient was not retained: %d", dispatched)
	}
	if pending := dispatchState(t, db, "recipient_info", "is_sent", 2); pending != 0 {
		t.Fatalf("limited recipient is not pending: %d", pending)
	}
}

func TestExplicitManagedResumeCannotBypassProviderCooldown(t *testing.T) {
	db := dispatchDB(t)
	ctx := context.Background()
	for _, statement := range mailprovider.SchemaStatements() {
		dispatchExec(t, db, statement)
	}
	dispatchExec(t, db, `ALTER TABLE email_tasks ADD COLUMN pause INT NOT NULL DEFAULT 1`)
	dispatchExec(t, db, `UPDATE email_tasks SET task_process=3 WHERE id=1`)
	dispatchExec(t, db, `CREATE TABLE okwhip_bulk_campaigns(task_id INT PRIMARY KEY)`)
	dispatchExec(t, db, `INSERT INTO okwhip_bulk_campaigns VALUES (1)`)
	dispatchExec(t, db, `INSERT INTO okwhip_mail_campaign_limit VALUES (true,'daily_quota_exceeded',?)`, time.Now().Add(time.Hour).Unix())
	if err := ResumeManagedHTTPSCampaign(ctx, 1); !mailprovider.IsLimit(err) {
		t.Fatalf("explicit resume bypassed the cooldown: %v", err)
	}
	if state := dispatchState(t, db, "email_tasks", "pause", 1); state != 1 {
		t.Fatalf("paused campaign changed state: %d", state)
	}
	dispatchExec(t, db, `UPDATE okwhip_mail_campaign_limit SET retry_at=1`)
	if err := ResumeManagedHTTPSCampaign(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if state := dispatchState(t, db, "email_tasks", "pause", 1); state != 0 {
		t.Fatalf("explicit resume did not unpause campaign: %d", state)
	}
}
