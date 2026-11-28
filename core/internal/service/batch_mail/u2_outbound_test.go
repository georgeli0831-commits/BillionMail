package batch_mail

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/quotedprintable"
	"net/mail"
	"net/url"
	"os"
	"strings"
	"testing"

	"billionmail-core/internal/model/entity"
	"billionmail-core/internal/service/mail_service"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/unsubscribe"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/panjf2000/ants/v2"
)

func u2OutboundDB(t *testing.T) gdb.DB {
	t.Helper()
	if os.Getenv("U2_TEST_POSTGRES") != "true" {
		t.Skip("requires isolated local PostgreSQL")
	}
	t.Setenv("U1_TEST_POSTGRES", "true")
	db := dispatchDB(t)
	t.Setenv("BILLIONMAIL_OKWHIP_U2_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_U2_PUBLIC_ORIGIN", "https://unsubscribe.example.invalid")
	for _, sql := range unsubscribe.SchemaStatements() {
		dispatchExec(t, db, sql)
	}
	dispatchExec(t, db, `CREATE TABLE bm_contact_groups(id INT PRIMARY KEY,name TEXT)`)
	dispatchExec(t, db, `INSERT INTO bm_contact_groups(id,name) VALUES(1,'explicit'),(2,'api_group_22')`)
	dispatchExec(t, db, `INSERT INTO bm_contacts(email,group_id,active,status,attribs,create_time) VALUES('Original@Example.invalid',1,1,1,'{}',0),('Original@Example.invalid',2,1,1,'{}',1)`)
	dispatchExec(t, db, `UPDATE email_tasks SET group_id=1 WHERE id=1`)
	return db
}

func TestU2OutgoingPostgres(t *testing.T) {
	db := u2OutboundDB(t)
	ctx := context.Background()
	factory, messages := u2SMTP(t)
	original := "Original@Example.invalid"
	log := ApiMailLog{Id: 1, Recipient: original, MessageId: "synthetic@example.invalid"}
	dispatchExec(t, db, `INSERT INTO api_mail_logs(id,recipient) VALUES(1,?)`, original)
	for _, api := range []entity.ApiTemplates{{Id: 11, GroupId: 1, TemplateId: 1, TrackClick: 1}, {Id: 22, TemplateId: 1, TrackClick: 1}} {
		wrong := entity.Contact{Id: 99, GroupId: 99, Email: original}
		contact, err := apiContactForIssuance(ctx, api, wrong, original)
		wantGroup := 1
		if api.Id == 22 {
			wantGroup = 2
		}
		if err != nil || contact.GroupId != wantGroup || contact.Id == 99 {
			t.Fatal("email-only cache selected wrong API group", err)
		}
		for _, toggle := range []int{0, 1} {
			api.Unsubscribe = toggle
			content, subject := processMailContentAndSubject(ctx, `<p>Offer</p>`, "synthetic", &api, contact, log)
			sender, _ := factory("sender@example.invalid")
			err = sendApiMailWithSender(ctx, &api, subject, content, log, sender)
			sender.Close()
			if err != nil {
				t.Fatal(err)
			}
			raw := receivedU2(t, messages)
			direct := assertOneClickRaw(t, raw, true)
			parsed, _ := url.Parse(direct)
			ref, err := unsubscribe.New(db).Lookup(ctx, parsed.Query().Get("token"))
			if err != nil || ref.GroupID != int64(wantGroup) || ref.APITemplateID != int64(api.Id) || ref.LogID != 1 || ref.Recipient != original {
				t.Fatal("API token attribution changed", err)
			}
			message, _ := mail.ReadMessage(bytes.NewReader(raw))
			if message.Header.Get("To") != original {
				t.Fatal("SMTP recipient bytes were normalized")
			}
			body, _ := io.ReadAll(quotedprintable.NewReader(message.Body))
			if strings.Contains(string(body), oneClickBodyPlaceholder) || strings.Contains(string(body), "Unsubscribe") != (toggle == 1) {
				t.Fatal("body unsubscribe toggle changed")
			}
			assertSyntheticDKIM(t, raw)
		}
	}
	for _, toggle := range []int{0, 1} {
		dispatchExec(t, db, `INSERT INTO recipient_info(task_id,recipient,is_sent) VALUES(1,?,2)`, original)
		task := &entity.EmailTask{Id: 1, GroupId: 1, TemplateId: 1, Addresser: "sender@example.invalid", Subject: "synthetic", Unsubscribe: toggle, TrackClick: 1}
		executor := &TaskExecutor{ctx: ctx, senderFactory: factory}
		content := executor.processEmailContent(ctx, "<p>Campaign</p>", task)
		result := executor.sendEmail(ctx, task, &entity.RecipientInfo{Id: toggle + 1, Recipient: original}, content)
		if !result.Success {
			t.Fatal(result.Error)
		}
		raw := receivedU2(t, messages)
		direct := assertOneClickRaw(t, raw, true)
		parsed, _ := url.Parse(direct)
		ref, err := unsubscribe.New(db).Lookup(ctx, parsed.Query().Get("token"))
		if err != nil || ref.TaskID != 1 || ref.GroupID != 1 || ref.ItemID != int64(toggle+1) || ref.Recipient != original {
			t.Fatal("campaign token attribution changed", err)
		}
	}
	// The common path used by exempt messages remains free of these headers.
	sender, _ := factory("sender@example.invalid")
	if err := sender.SendWithContext(ctx, mail_service.NewMessage("exempt", "welcome"), []string{original}); err != nil {
		t.Fatal(err)
	}
	sender.Close()
	assertOneClickRaw(t, receivedU2(t, messages), false)
	// Off performs no U2 group/token lookup and preserves authored bytes.
	t.Setenv("BILLIONMAIL_OKWHIP_U2_ENABLED", "false")
	dispatchExec(t, db, `ALTER TABLE okwhip_unsubscribe_tokens RENAME TO retained_u2_tokens`)
	dispatchExec(t, db, `ALTER TABLE bm_contact_groups RENAME TO retained_groups`)
	cached := entity.Contact{GroupId: 99}
	if got, err := apiContactForIssuance(ctx, entity.ApiTemplates{}, cached, original); err != nil || got.GroupId != 99 {
		t.Fatal("off group path changed")
	}
	sender, _ = factory("sender@example.invalid")
	if err := sendApiMailWithSender(ctx, &entity.ApiTemplates{}, "off", oneClickBodyPlaceholder, log, sender); err != nil {
		t.Fatal(err)
	}
	sender.Close()
	raw := receivedU2(t, messages)
	assertOneClickRaw(t, raw, false)
	if !bytes.Contains(raw, []byte(oneClickBodyPlaceholder)) {
		t.Fatal("off path rewrote content")
	}
}

func TestU2IssuanceFailurePostgres(t *testing.T) {
	db := u2OutboundDB(t)
	ctx := context.Background()
	original := "Original@Example.invalid"
	dispatchExec(t, db, `INSERT INTO api_mail_logs(id,recipient) VALUES(1,?)`, original)
	log := ApiMailLog{Id: 1, Recipient: original}
	api := &entity.ApiTemplates{Id: 11, GroupId: 1}
	dispatchExec(t, db, `ALTER TABLE okwhip_unsubscribe_tokens RENAME TO temporarily_unavailable_tokens`)
	for _, send := range []func() error{
		func() error { return sendApiMailWithSender(ctx, api, "test", "test", log, nil) },
		func() error { return sendApiMail(ctx, api, "test", "test", log) },
	} {
		var retry *suppression.LookupError
		if err := send(); !errors.As(err, &retry) || dispatchState(t, db, "api_mail_logs", "status", 1) != 0 {
			t.Fatal("issuance storage outage became SMTP/permanent outcome", err)
		}
	}
	dispatchExec(t, db, `INSERT INTO recipient_info(id,task_id,recipient,is_sent) VALUES(1,1,?,2)`, original)
	pool, err := ants.NewPool(1)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Release()
	calls := 0
	executor := &TaskExecutor{ctx: ctx, pool: pool, rateController: NewSimpleRateController(100000), senderFactory: func(string) (*mail_service.EmailSender, error) {
		calls++
		return nil, errors.New("SMTP must not start")
	}}
	task := &entity.EmailTask{Id: 1, GroupId: 1, Addresser: "sender@example.invalid"}
	recipient := &entity.RecipientInfo{Id: 1, Recipient: original}
	err = executor.processRecipientBatch(ctx, task, []*entity.RecipientInfo{recipient}, "fixture")
	var retry *suppression.LookupError
	if !errors.As(err, &retry) || calls != 0 || dispatchState(t, db, "recipient_info", "is_sent", 1) != 0 || executor.failedCount.Load() != 0 {
		t.Fatal("campaign issuance outage was not retryable before SMTP", err)
	}
	dispatchExec(t, db, `ALTER TABLE temporarily_unavailable_tokens RENAME TO okwhip_unsubscribe_tokens`)
	// Immutable group metadata is terminal, not a RecipientError or LookupError.
	dispatchExec(t, db, `UPDATE recipient_info SET is_sent=2 WHERE id=1`)
	task.GroupId = 0
	if err = executor.processRecipientBatch(ctx, task, []*entity.RecipientInfo{recipient}, "fixture"); err != nil || calls != 0 || dispatchState(t, db, "recipient_info", "is_sent", 1) != 1 || executor.failedCount.Load() != 1 {
		t.Fatal("invalid immutable metadata poisoned pending work", err)
	}
	dispatchExec(t, db, `INSERT INTO api_mail_logs(id,api_id,recipient) VALUES(2,999,?)`, original)
	worker := &WorkerPool{cache: &CacheData{ApiTemplates: map[int]entity.ApiTemplates{999: {Id: 999, TemplateId: 1}}, EmailTemplates: map[int]entity.EmailTemplate{1: {Id: 1, Content: "fixture"}}, Contacts: map[string]entity.Contact{original: {Email: original}}}}
	worker.processMail(ctx, ApiMailLog{Id: 2, ApiId: 999, Recipient: original})
	if dispatchState(t, db, "api_mail_logs", "status", 2) != StatusFailed {
		t.Fatal("immutable API metadata remained pending")
	}
	if _, err = issueAPIOneClick(ctx, &entity.ApiTemplates{Id: 999}, log); err == nil || policySendError(err) || suppression.IsRecipientError(err) {
		t.Fatal("missing exact auto group misclassified", err)
	}
}

func TestU2IssuanceErrorClassification(t *testing.T) {
	for _, cause := range []error{errors.New("temporary token database failure"), errors.New("temporary random entropy failure")} {
		var lookup *suppression.LookupError
		err := oneClickIssuanceError(&unsubscribe.UnavailableError{Err: cause})
		if !errors.As(err, &lookup) || !errors.Is(err, cause) || suppression.IsRecipientError(err) {
			t.Fatal("temporary issuance failure lost retry provenance")
		}
	}
	invalid := &unsubscribe.ValidationError{Message: "invalid immutable metadata"}
	if oneClickIssuanceError(invalid) != invalid || policySendError(invalid) || suppression.IsRecipientError(invalid) {
		t.Fatal("metadata became a retry or recipient-format error")
	}
}

func TestU2SMTPFailureIsTerminalPostgres(t *testing.T) {
	db := u2OutboundDB(t)
	ctx := context.Background()
	original := "Original@Example.invalid"
	dispatchExec(t, db, `INSERT INTO recipient_info(id,task_id,recipient,is_sent) VALUES(1,1,?,2)`, original)
	factory, messages := u2SMTPResponse(t, "550 synthetic rejection after DATA\r\n")
	pool, err := ants.NewPool(1)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Release()
	executor := &TaskExecutor{ctx: ctx, pool: pool, rateController: NewSimpleRateController(100000), senderFactory: factory}
	task := &entity.EmailTask{Id: 1, GroupId: 1, Addresser: "sender@example.invalid"}
	if err = executor.processRecipientBatch(ctx, task, []*entity.RecipientInfo{{Id: 1, Recipient: original}}, "fixture"); err != nil {
		t.Fatal(err)
	}
	// EmailSender retains its original reconnect retry. Its final SMTP outcome is
	// terminal for the task, never turned into deferred U2 issuance work.
	assertOneClickRaw(t, receivedU2(t, messages), true)
	assertOneClickRaw(t, receivedU2(t, messages), true)
	if dispatchState(t, db, "recipient_info", "is_sent", 1) != 1 || executor.failedCount.Load() != 1 || executor.sentCount.Load() != 0 {
		t.Fatal("SMTP outcome was requeued")
	}
}
