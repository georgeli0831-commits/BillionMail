package batch_mail

import (
	"context"
	"errors"
	"testing"
	"time"

	"billionmail-core/internal/model/entity"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/panjf2000/ants/v2"
)

// Run a real recipient loop to partial progress, cancel it, then resume through
// ProcessTask with U1 disabled. Neither historical terminal rows nor the feature
// tables may be consulted as a send-success signal during the restart.
func testU1DisableRestart(t *testing.T, db gdb.DB) {
	ctx := context.Background()
	dispatchExec(t, db, `ALTER TABLE email_tasks ADD COLUMN task_name TEXT DEFAULT 'synthetic',ADD COLUMN addresser TEXT DEFAULT 'sender@example.invalid',ADD COLUMN full_name TEXT DEFAULT '',ADD COLUMN recipient_count INT DEFAULT 2,ADD COLUMN pause INT DEFAULT 0,ADD COLUMN template_id INT DEFAULT 1,ADD COLUMN is_record INT DEFAULT 0,ADD COLUMN unsubscribe INT DEFAULT 0,ADD COLUMN threads INT DEFAULT 1,ADD COLUMN track_open INT DEFAULT 0,ADD COLUMN track_click INT DEFAULT 0,ADD COLUMN start_time INT DEFAULT 0,ADD COLUMN create_time INT DEFAULT 0,ADD COLUMN update_time INT DEFAULT 0,ADD COLUMN remark TEXT DEFAULT '',ADD COLUMN active INT DEFAULT 1,ADD COLUMN add_type INT DEFAULT 0,ADD COLUMN sends_count INT DEFAULT 0,ADD COLUMN delivered_count INT DEFAULT 0,ADD COLUMN bounced_count INT DEFAULT 0,ADD COLUMN deferred_count INT DEFAULT 0,ADD COLUMN stats_update_time INT DEFAULT 0,ADD COLUMN tag_ids TEXT DEFAULT '',ADD COLUMN tag_logic TEXT DEFAULT '',ADD COLUMN use_tag_filter INT DEFAULT 0`)
	dispatchExec(t, db, `CREATE TABLE email_templates(id INT PRIMARY KEY,temp_name TEXT,add_type INT,content TEXT,render TEXT,create_time INT,update_time INT)`)
	dispatchExec(t, db, `INSERT INTO email_templates(id,content) VALUES(1,'<p>synthetic restart</p>')`)
	dispatchExec(t, db, `CREATE TABLE bm_campaign_warmup(id BIGINT,task_id BIGINT,warmup_id BIGINT)`)
	dispatchExec(t, db, `INSERT INTO bm_contacts(email,group_id,active,status,attribs,create_time) VALUES('blocked@blocked.invalid',1,1,1,'{}',0),('allowed@example.invalid',1,1,1,'{}',0)`)
	dispatchExec(t, db, `INSERT INTO recipient_info(task_id,recipient) VALUES(1,'blocked@blocked.invalid'),(1,'allowed@example.invalid')`)
	dispatchExec(t, db, `INSERT INTO okwhip_suppressions(kind,value,reason,source,created_at,updated_at,created_by) VALUES('domain','blocked.invalid','synthetic','fixture',0,0,'fixture')`)
	factory, smtpCount := dispatchServer(t)
	pool, err := ants.NewPool(1)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Release()
	firstCtx, cancelFirst := context.WithCancel(ctx)
	defer cancelFirst()
	rate := NewSimpleRateController(1)
	rate.sendTokens = 1
	first := &TaskExecutor{ctx: firstCtx, pool: pool, rateController: rate, senderFactory: factory}
	task := &entity.EmailTask{Id: 1, Addresser: "sender@example.invalid", Subject: "synthetic", TemplateId: 1, Threads: 1}
	firstDone := make(chan error, 1)
	go func() { firstDone <- first.processTaskRecipients(firstCtx, task, "<p>synthetic</p>") }()
	deadline := time.After(5 * time.Second)
	for dispatchState(t, db, "recipient_info", "is_sent", 1) != 3 {
		select {
		case <-deadline:
			t.Fatal("first loop did not persist terminal suppression")
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancelFirst()
	select {
	case err := <-firstDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel result: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("first recipient loop did not shut down")
	}
	if smtpCount.Load() != 0 || dispatchState(t, db, "recipient_info", "is_sent", 2) != 0 {
		t.Fatal("unstarted recipient was sent or stranded")
	}
	if complete, err := first.isTaskComplete(ctx, 1); err != nil || complete {
		t.Fatal("partial task considered complete")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "false")
	// The off restart must complete with the feature tables unavailable, proving
	// that the compatibility check adds no U1-specific query on the disabled path.
	dispatchExec(t, db, `ALTER TABLE okwhip_suppressed_dispatch RENAME TO retained_suppressed_dispatch`)
	dispatchExec(t, db, `ALTER TABLE okwhip_suppressions RENAME TO retained_suppressions`)
	restartCtx, cancelRestart := context.WithTimeout(ctx, 5*time.Second)
	defer cancelRestart()
	restarted := &TaskExecutor{ctx: restartCtx, cancel: cancelRestart, senderFactory: factory, startTime: time.Now()}
	RegisterTaskExecutor(1, restarted)
	t.Cleanup(func() { RemoveTaskExecutor(1) })
	if err := restarted.ProcessTask(restartCtx); err != nil {
		t.Fatalf("disabled restart: %v", err)
	}
	if dispatchState(t, db, "email_tasks", "task_process", 1) != 2 {
		t.Fatal("restarted task never reached completed state")
	}
	sent, err := db.GetCount(ctx, `SELECT COUNT(*) FROM recipient_info WHERE is_sent=1`)
	if err != nil {
		t.Fatal(err)
	}
	suppressed, err := db.GetCount(ctx, `SELECT COUNT(*) FROM recipient_info WHERE is_sent=3`)
	if err != nil {
		t.Fatal(err)
	}
	if smtpCount.Load() != 1 || sent != 1 || suppressed != 1 || restarted.sentCount.Load() != 1 || restarted.failedCount.Load() != 0 {
		t.Fatalf("restart mixed terminal and sent: SMTP=%d sent=%d suppressed=%d metrics=%d/%d", smtpCount.Load(), sent, suppressed, restarted.sentCount.Load(), restarted.failedCount.Load())
	}
}
