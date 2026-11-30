package batch_mail

import (
	"billionmail-core/internal/model/entity"
	"billionmail-core/internal/service/outboundpolicy"
	"context"
	"testing"
)

func TestB2DispatchStopsBeforeStorageAndSender(t *testing.T) {
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
	ctx := context.Background()
	ProcessEmailTasks(ctx)
	ProcessApiMailQueueWithLock(ctx)
	ProcessApiMailQueue(ctx)
	p := &WorkerPool{} // no cache, workers or sender exist in the blocked path
	p.Start(ctx)
	p.processMail(ctx, ApiMailLog{})
	e := &TaskExecutor{}
	e.isPaused.Store(true)
	if !outboundpolicy.IsDisabled(e.ProcessTask(ctx)) || e.IsRunning() {
		t.Fatal("blocked executor changed running state")
	}
	if !outboundpolicy.IsDisabled(e.ResumeTask(1)) || !e.IsPaused() {
		t.Fatal("blocked resume changed paused state")
	}
	if id, err := CreateTask(ctx, CreateTaskArgs{}); id != 0 || !outboundpolicy.IsDisabled(err) {
		t.Fatalf("service task create not blocked: %d, %v", id, err)
	}
	if result, err := CreateTaskWithRecipients(ctx, nil, 0); result.ID != 0 || !outboundpolicy.IsDisabled(err) {
		t.Fatalf("service recipient submission not blocked: %+v, %v", result, err)
	}
	if err := sendApiMailWithSender(ctx, nil, "", "", ApiMailLog{}, nil); !outboundpolicy.IsDisabled(err) {
		t.Fatalf("direct queued sender not blocked: %v", err)
	}
	if err := sendApiMail(ctx, nil, "", "", ApiMailLog{}); !outboundpolicy.IsDisabled(err) {
		t.Fatalf("direct API sender not blocked: %v", err)
	}
	result := e.sendEmail(ctx, nil, &entity.RecipientInfo{Id: 1}, "")
	if !outboundpolicy.IsDisabled(result.Error) || result.Success || !apiHandledSendError(result.Error) || !policySendError(result.Error) {
		t.Fatal("disabled work was treated as an SMTP result")
	}
}

// Uses the project's existing lease-serialized disposable PG fixture only.
// A missing fixture skips this test; unit success is not PG acceptance.
func TestB2PendingWorkUnchangedPostgres(t *testing.T) {
	db := dispatchDB(t)
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
	ctx := context.Background()
	dispatchExec(t, db, `UPDATE email_tasks SET task_process=0 WHERE id=1`)
	dispatchExec(t, db, `INSERT INTO api_mail_logs(id,api_id,recipient,addresser,message_id,status) VALUES(1,1,'recipient@example.invalid','sender@example.invalid','synthetic',0)`)
	dispatchExec(t, db, `INSERT INTO recipient_info(id,task_id,recipient,is_sent) VALUES(1,1,'recipient@example.invalid',0)`)
	ProcessEmailTasks(ctx)
	ProcessApiMailQueueWithLock(ctx)
	ProcessApiMailQueue(ctx)
	(&WorkerPool{}).processMail(ctx, ApiMailLog{Id: 1})
	if state := dispatchState(t, db, "api_mail_logs", "status", 1); state != StatusPending {
		t.Fatalf("pending API row changed: %d", state)
	}
	if state := dispatchState(t, db, "recipient_info", "is_sent", 1); state != 0 {
		t.Fatalf("pending campaign recipient changed: %d", state)
	}
	if state := dispatchState(t, db, "email_tasks", "task_process", 1); state != 0 {
		t.Fatalf("pending campaign changed: %d", state)
	}
}
