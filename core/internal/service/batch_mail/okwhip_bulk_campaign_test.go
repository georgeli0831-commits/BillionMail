package batch_mail

import (
	"context"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/model/entity"
	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/mailprovider"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/outboundpolicy"
	"github.com/gogf/gf/v2/database/gdb"
)

func TestManagedBulkCampaignDispatchPostgres(t *testing.T) {
	db := u2OutboundDB(t)
	ctx := context.Background()
	t.Setenv(outboundpolicy.EnvHTTPSPermitted, "true")
	outboundpolicy.SetHTTPSRoute(func() bool { return true })
	t.Cleanup(func() { outboundpolicy.SetHTTPSRoute(mailprovider.Active) })
	for _, statement := range mailprovider.SchemaStatements() {
		dispatchExec(t, db, statement)
	}
	for _, statement := range bulkmail.CampaignSchemaStatements() {
		dispatchExec(t, db, statement)
	}
	for _, statement := range bulkmail.ConsentSchemaStatements() {
		dispatchExec(t, db, statement)
	}
	dispatchExec(t, db, "ALTER TABLE email_tasks ADD COLUMN pause INT DEFAULT 0, ADD COLUMN remark TEXT")
	dispatchExec(t, db, `INSERT INTO okwhip_bulk_campaigns
 (review_id,task_id,queued_by,queued_at,fingerprint,request_hash,recipient_count,frozen) VALUES
 (1,1,1,1,'synthetic','synthetic',1,'{}')`)
	const recipientAddress = "NewSubscriber@fixture.invalid"
	dispatchExec(t, db, "INSERT INTO recipient_info(id,task_id,recipient,is_sent) VALUES(99,1,?,2)", recipientAddress)
	dispatchExec(t, db, "INSERT INTO okwhip_bulk_campaign_recipients(email,task_id,recipient_id) VALUES(?,1,99)", strings.ToLower(recipientAddress))
	at := time.Now().Add(-time.Minute).Unix()
	if _, err := bulkmail.RecordConsent(ctx, db, 1, bulkmail.ConsentInput{
		Email: recipientAddress, Source: "recipient_reply", Reference: "synthetic subscriber proof", OccurredAt: at, Explicit: true,
	}); err != nil {
		t.Fatal(err)
	}
	identity := mailprovider.SenderIdentity{Email: "sales@fixture.invalid", DisplayName: "Synthetic Bulk", ReplyTo: "sales@fixture.invalid", ReplyConfirmed: true}
	originalSender, originalDeliver := frozenSender, frozenDeliver
	t.Cleanup(func() { frozenSender, frozenDeliver = originalSender, originalDeliver })
	frozenSender = func(string) (mailprovider.SenderIdentity, error) { return identity, nil }
	calls := 0
	started, release := make(chan struct{}), make(chan struct{})
	frozenDeliver = func(ctx context.Context, m mailprovider.Mail) (mailprovider.Result, error) {
		if gdb.TXFromCtx(ctx, db.GetGroup()) != nil {
			t.Fatal("the provider must commit a separate ledger transaction")
		}
		if m.BeforeDispatch == nil {
			t.Fatal("the durable start is missing the recipient check")
		}
		if err := db.Transaction(ctx, m.BeforeDispatch); err != nil {
			return mailprovider.Result{}, err
		}
		calls++
		if len(m.To) != 1 || m.To[0] != recipientAddress || m.From != identity.From() || m.ReplyTo != identity.ReplyTo ||
			m.Subject != "Frozen subject" || !strings.Contains(m.HTML, "https://unsubscribe.example.invalid") ||
			m.Headers["List-Unsubscribe-Post"] != "List-Unsubscribe=One-Click" || m.DispatchKey != "campaign:1:99" {
			t.Fatalf("invalid frozen wire message: %#v", m)
		}
		close(started)
		<-release
		return mailprovider.Result{ID: "synthetic-provider-accepted"}, nil
	}
	e := &TaskExecutor{frozenCampaign: &bulkmail.FrozenCampaign{Sender: identity, GroupID: 1,
		Subject: "Frozen subject", HTML: `<a href="` + oneClickBodyPlaceholder + `">Unsubscribe</a>`}}
	task := &entity.EmailTask{Id: 1, TaskName: "okwhip_bulk_review_1", Subject: "Changed after approval"}
	recipient := &entity.RecipientInfo{Id: 99, Recipient: recipientAddress}
	result := make(chan *SendResult, 1)
	go func() { result <- e.sendEmail(ctx, task, recipient, "changed") }()
	select {
	case <-started:
	case res := <-result:
		t.Fatalf("synthetic provider was never reached: %#v", res)
	case <-time.After(5 * time.Second):
		t.Fatal("synthetic dispatch did not start")
	}
	revokeCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	_, revokeErr := bulkmail.RevokeConsent(revokeCtx, db, 1, bulkmail.ConsentRevokeInput{
		Email: recipientAddress, Reference: "synthetic subscriber withdrawal", OccurredAt: at + 1,
	})
	close(release)
	sent := <-result
	if revokeErr != nil || !sent.Success || calls != 1 {
		t.Fatalf("withdrawal waited for the synthetic provider: %v, %#v", revokeErr, sent)
	}
	if sent := e.sendEmail(ctx, task, recipient, "changed"); !suppression.IsSuppressed(sent.Error) || calls != 1 {
		t.Fatalf("withdrawal did not block dispatch: %#v; calls %d", sent, calls)
	}
	frozenSender = func(string) (mailprovider.SenderIdentity, error) {
		return mailprovider.SenderIdentity{}, mailprovider.ErrSenderIdentity
	}
	if sent := e.sendEmail(ctx, task, recipient, "changed"); !outboundpolicy.IsDisabled(sent.Error) ||
		dispatchState(t, db, "email_tasks", "pause", 1) != 1 || calls != 1 {
		t.Fatalf("sender failure did not preserve and pause the campaign: %#v", sent)
	}
}
