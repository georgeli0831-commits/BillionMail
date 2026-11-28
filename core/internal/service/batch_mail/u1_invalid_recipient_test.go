package batch_mail

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/model/entity"
	"billionmail-core/internal/service/okwhip/suppression"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/panjf2000/ants/v2"
)

func testU1InvalidQueuedRecipients(t *testing.T, db gdb.DB) {
	ctx := context.Background()
	invalids := []string{"bad@@example.invalid", "用户@example.invalid", "Display <recipient@example.invalid>"}
	t.Run("API_fails_each_invalid_queue_item_once", func(t *testing.T) {
		dispatchExec(t, db, `CREATE TABLE invalid_api_transitions(id INT)`)
		dispatchExec(t, db, `CREATE FUNCTION record_invalid_api_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.status=3 AND OLD.status=0 THEN INSERT INTO invalid_api_transitions VALUES(NEW.id); END IF; RETURN NEW; END $$`)
		dispatchExec(t, db, `CREATE TRIGGER record_invalid_api_failure AFTER UPDATE ON api_mail_logs FOR EACH ROW EXECUTE FUNCTION record_invalid_api_failure()`)
		for _, recipient := range invalids {
			dispatchExec(t, db, `INSERT INTO api_mail_logs(recipient) VALUES(?)`, recipient)
		}
		ProcessApiMailQueue(ctx)
		ProcessApiMailQueue(ctx)
		for index, recipient := range invalids {
			row, err := db.GetOne(ctx, `SELECT status,error_message,recipient FROM api_mail_logs WHERE id=?`, index+1)
			if err != nil || row["status"].Int() != 3 || !strings.Contains(row["error_message"].String(), "invalid recipient:") || row["recipient"].String() != recipient {
				t.Fatalf("invalid API state: %+v %v", row, err)
			}
			// Both send implementations must fail before dereferencing a sender or
			// loading credentials, without writing a second terminal transition.
			log := ApiMailLog{Id: int64(index + 1), Recipient: recipient}
			if err := sendApiMailWithSender(ctx, &entity.ApiTemplates{}, "synthetic", "fixture", log, nil); !suppression.IsRecipientError(err) {
				t.Fatalf("active invalid error: %v", err)
			}
			if err := sendApiMail(ctx, &entity.ApiTemplates{}, "synthetic", "fixture", log); !suppression.IsRecipientError(err) {
				t.Fatalf("legacy invalid error: %v", err)
			}
		}
		count, err := db.GetCount(ctx, `SELECT COUNT(*) FROM invalid_api_transitions`)
		if err != nil || count != len(invalids) {
			t.Fatalf("invalid API items retried: transitions=%d err=%v", count, err)
		}
	})
	t.Run("API_terminal_write_failure_stays_retryable", func(t *testing.T) {
		invalid := "write-failure@@example.invalid"
		dispatchExec(t, db, `INSERT INTO api_mail_logs(recipient) VALUES(?)`, invalid)
		dispatchExec(t, db, `CREATE FUNCTION reject_invalid_terminal_write() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.recipient='write-failure@@example.invalid' AND NEW.status=3 THEN RAISE EXCEPTION 'synthetic terminal write failure'; END IF; RETURN NEW; END $$`)
		dispatchExec(t, db, `CREATE TRIGGER reject_invalid_terminal_write BEFORE UPDATE ON api_mail_logs FOR EACH ROW EXECUTE FUNCTION reject_invalid_terminal_write()`)
		err := apiDispatchGuard(ctx, ApiMailLog{Id: 4, Recipient: invalid})
		var lookup *suppression.LookupError
		if !errors.As(err, &lookup) || dispatchState(t, db, "api_mail_logs", "status", 4) != 0 {
			t.Fatalf("terminal storage failure misclassified: %v", err)
		}
		dispatchExec(t, db, `DROP TRIGGER reject_invalid_terminal_write ON api_mail_logs`)
		dispatchExec(t, db, `DROP FUNCTION reject_invalid_terminal_write()`)
		ProcessApiMailQueue(ctx)
		if dispatchState(t, db, "api_mail_logs", "status", 4) != 3 {
			t.Fatal("recovered permanent failure not finalized")
		}
	})
	for _, invalid := range invalids {
		t.Run("campaign_mixed/"+invalid, func(t *testing.T) {
			dispatchExec(t, db, `TRUNCATE recipient_info RESTART IDENTITY`)
			before := "OriginalBefore@Example.invalid"
			after := "OriginalAfter@Example.invalid"
			for _, recipient := range []string{before, invalid, after} {
				dispatchExec(t, db, `INSERT INTO recipient_info(task_id,recipient) VALUES(1,?)`, recipient)
			}
			factory, smtpCount := dispatchServer(t)
			pool, err := ants.NewPool(1)
			if err != nil {
				t.Fatal(err)
			}
			defer pool.Release()
			runCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			executor := &TaskExecutor{ctx: runCtx, pool: pool, rateController: NewSimpleRateController(100000), senderFactory: factory}
			task := &entity.EmailTask{Id: 1, Addresser: "sender@example.invalid", Subject: "synthetic"}
			if err := executor.processTaskRecipients(runCtx, task, "<p>synthetic</p>"); err != nil {
				t.Fatalf("mixed queue did not terminate: %v", err)
			}
			// Re-enter the actual loop: no completed recipient can be fetched again.
			if err := executor.processTaskRecipients(runCtx, task, "<p>synthetic</p>"); err != nil {
				t.Fatal(err)
			}
			complete, err := executor.isTaskComplete(ctx, 1)
			if err != nil || !complete || smtpCount.Load() != 2 || executor.sentCount.Load() != 2 || executor.failedCount.Load() != 1 {
				t.Fatalf("mixed queue: complete=%v err=%v SMTP=%d sent=%d failed=%d", complete, err, smtpCount.Load(), executor.sentCount.Load(), executor.failedCount.Load())
			}
			rows, err := db.GetAll(ctx, `SELECT recipient,is_sent FROM recipient_info ORDER BY id`)
			if err != nil {
				t.Fatal(err)
			}
			for index, recipient := range []string{before, invalid, after} {
				if rows[index]["recipient"].String() != recipient || rows[index]["is_sent"].Int() != 1 {
					t.Fatal("recipient bytes rewritten or row not terminal", fmt.Sprint(rows))
				}
			}
		})
	}
	t.Run("campaign_invalid_terminal_write_recovers_without_SMTP_replay", func(t *testing.T) {
		dispatchExec(t, db, `TRUNCATE recipient_info RESTART IDENTITY`)
		for _, recipient := range []string{"first@example.invalid", "temporary@@example.invalid", "last@example.invalid"} {
			dispatchExec(t, db, `INSERT INTO recipient_info(task_id,recipient) VALUES(1,?)`, recipient)
		}
		dispatchExec(t, db, `CREATE SEQUENCE invalid_campaign_write_attempts`)
		dispatchExec(t, db, `CREATE FUNCTION reject_invalid_campaign_terminal() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.recipient='temporary@@example.invalid' AND NEW.is_sent=1 THEN PERFORM nextval('invalid_campaign_write_attempts'); RAISE EXCEPTION 'synthetic invalid terminal write failure'; END IF; RETURN NEW; END $$`)
		dispatchExec(t, db, `CREATE TRIGGER reject_invalid_campaign_terminal BEFORE UPDATE ON recipient_info FOR EACH ROW EXECUTE FUNCTION reject_invalid_campaign_terminal()`)
		factory, smtpCount := dispatchServer(t)
		pool, err := ants.NewPool(1)
		if err != nil {
			t.Fatal(err)
		}
		defer pool.Release()
		runCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		executor := &TaskExecutor{ctx: runCtx, pool: pool, rateController: NewSimpleRateController(100000), senderFactory: factory}
		done := make(chan error, 1)
		go func() {
			done <- executor.processTaskRecipients(runCtx, &entity.EmailTask{Id: 1, Addresser: "sender@example.invalid", Subject: "synthetic"}, "<p>synthetic</p>")
		}()
		deadline := time.After(4 * time.Second)
		for {
			attempted, err := db.GetOne(ctx, `SELECT is_called FROM invalid_campaign_write_attempts`)
			if err != nil {
				t.Fatal(err)
			}
			if attempted["is_called"].Bool() && smtpCount.Load() == 2 {
				break
			}
			select {
			case <-deadline:
				t.Fatal("invalid terminal write was not attempted")
			case <-time.After(10 * time.Millisecond):
			}
		}
		if dispatchState(t, db, "recipient_info", "is_sent", 2) != 0 || executor.failedCount.Load() != 0 {
			t.Fatal("invalid write outage finalized or stranded the pending row")
		}
		if complete, err := executor.isTaskComplete(ctx, 1); err != nil || complete {
			t.Fatal("invalid terminal write failure considered complete")
		}
		dispatchExec(t, db, `DROP TRIGGER reject_invalid_campaign_terminal ON recipient_info`)
		dispatchExec(t, db, `DROP FUNCTION reject_invalid_campaign_terminal()`)
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(6 * time.Second):
			t.Fatal("same loop did not recover invalid terminal write")
		}
		if complete, err := executor.isTaskComplete(ctx, 1); err != nil || !complete || smtpCount.Load() != 2 || executor.sentCount.Load() != 2 || executor.failedCount.Load() != 1 {
			t.Fatalf("recovery mixed SMTP and permanent failure: complete=%v err=%v SMTP=%d sent=%d failed=%d", complete, err, smtpCount.Load(), executor.sentCount.Load(), executor.failedCount.Load())
		}
		duplicate := make(chan *SendResult, 1)
		duplicate <- &SendResult{RecipientID: 2, Error: &suppression.RecipientError{Recipient: "temporary@@example.invalid", Reason: "invalid email address"}}
		close(duplicate)
		if err := executor.processSendResults(ctx, duplicate); err != nil || executor.failedCount.Load() != 1 {
			t.Fatal("duplicate terminal result counted twice", err)
		}
	})
	count, err := db.GetCount(ctx, `SELECT COUNT(*) FROM okwhip_suppressed_dispatch`)
	if err != nil || count != 0 {
		t.Fatalf("invalid recipients entered suppression registry: %d %v", count, err)
	}
}
