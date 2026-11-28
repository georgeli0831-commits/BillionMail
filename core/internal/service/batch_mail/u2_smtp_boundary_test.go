package batch_mail

import (
	"context"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/model/entity"
)

func TestU2APIQueueKeepsSMTPOutcomeAfterRetryLookupPostgres(t *testing.T) {
	db := u2OutboundDB(t)
	ctx := context.Background()
	original := "Original@Example.invalid"
	dispatchExec(t, db, `INSERT INTO api_mail_logs(id,recipient) VALUES(1,?),(2,?)`, original, original)
	api := &entity.ApiTemplates{Id: 11, GroupId: 1}
	// The fixture accepts a complete DATA payload, then disconnects. The policy
	// table becomes unavailable before the sender reconnects for its guard check.
	mutation := make(chan error, 1)
	factory, messages := u2SMTPFlow(t, "", func() {
		_, err := db.Exec(ctx, `ALTER TABLE okwhip_suppressions RENAME TO retry_lookup_unavailable`)
		mutation <- err
	})
	sender, _ := factory("sender@example.invalid")
	deliverQueuedAPI(ctx, api, "synthetic", "fixture", ApiMailLog{Id: 1, Recipient: original, MessageId: "uncertain@example.invalid"}, sender)
	sender.Close()
	select {
	case err := <-mutation:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("DATA callback did not run")
	}
	assertOneClickRaw(t, receivedU2(t, messages), true)
	select {
	case <-messages:
		t.Fatal("reconnect lookup outage replayed DATA")
	default:
	}
	row, err := db.GetOne(ctx, `SELECT status,error_message FROM api_mail_logs WHERE id=1`)
	if err != nil || row["status"].Int() != StatusFailed || strings.Contains(row["error_message"].String(), "suppression lookup unavailable") {
		t.Fatal("SMTP outcome was replaced by deferred lookup work", err)
	}
	// In contrast, a first guard failure stays pending and writes no DATA.
	freshFactory, freshMessages := u2SMTP(t)
	fresh, _ := freshFactory("sender@example.invalid")
	deliverQueuedAPI(ctx, api, "synthetic", "fixture", ApiMailLog{Id: 2, Recipient: original}, fresh)
	fresh.Close()
	if dispatchState(t, db, "api_mail_logs", "status", 2) != StatusPending {
		t.Fatal("first guard lookup failure became permanent")
	}
	select {
	case <-freshMessages:
		t.Fatal("first lookup failure entered SMTP")
	default:
	}
}
