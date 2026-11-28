// Okwhip modification, 2026-11-29: U1 contact and queue writes are atomic.
package batch_mail

import (
	v1 "billionmail-core/api/batch_mail/v1"
	"billionmail-core/internal/model/entity"
	"billionmail-core/internal/service/mail_service"
	"billionmail-core/internal/service/okwhip"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/webhook"
	"billionmail-core/internal/service/public"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

type recipientProcessError struct{ error }

// All operations use the explicit TX. Conflict-safe inserts preserve an existing
// group opt-out; a failed outer queue insert rolls back every new contact/group.
func processAPIContactTx(ctx context.Context, tx gdb.TX, api *entity.ApiTemplates, email string) error {
	group := api.GroupId
	now := time.Now().Unix()
	if group == 0 {
		name := fmt.Sprintf("api_group_%d", api.Id)
		if _, err := tx.Ctx(ctx).Exec(`INSERT INTO bm_contact_groups(name,description,create_time,update_time)
 VALUES (?,?,?,?) ON CONFLICT(name) DO NOTHING`, name,
			fmt.Sprintf(public.LangCtx(ctx, "API %d automatically created contact group"), api.Id), now, now); err != nil {
			return err
		}
		row, err := tx.GetOne(`SELECT id FROM bm_contact_groups WHERE name=?`, name)
		if err != nil {
			return err
		}
		group = row["id"].Int()
	}
	if _, err := tx.Ctx(ctx).Exec(`INSERT INTO bm_contacts(email,group_id,active,status,create_time)
 VALUES (?,?,1,1,?) ON CONFLICT(email,group_id) DO NOTHING`, email, group, now); err != nil {
		return err
	}
	row, err := tx.GetOne(`SELECT active FROM bm_contacts WHERE email=? AND group_id=?`, email, group)
	if err != nil {
		return err
	}
	if len(row) == 0 || row["active"].Int() == 0 {
		return errors.New("the recipient has unsubscribed from the current group and cannot send")
	}
	return nil
}

func u1SubmissionCode(err error) int {
	var contactErr *recipientProcessError
	if suppression.IsSuppressed(err) || suppression.IsRecipientError(err) || errors.As(err, &contactErr) {
		return 1003
	}
	return 1005
}

func submitSingleU1(ctx context.Context, api *entity.ApiTemplates, req *v1.ApiMailSendReq, externalID string) (*v1.ApiMailSendRes, error) {
	res := &v1.ApiMailSendRes{}
	if req.Addresser == "" {
		req.Addresser = api.Addresser
	}
	var err error
	if okwhip.Enabled() {
		var ids okwhip.Identifiers
		var duplicate bool
		ids, duplicate, err = recordBM1Log(ctx, api, req, externalID)
		if err == nil {
			res.Data = ids
		}
		if err == nil && duplicate {
			res.Code = 1006
			res.SetError(errors.New("duplicate external_id"))
			return res, nil
		}
	} else {
		sender, senderErr := mail_service.NewEmailSenderWithLocal(req.Addresser)
		if sender != nil {
			defer sender.Close()
		}
		err = g.DB().Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
			if err := suppression.CheckTx(ctx, tx, req.Recipient); err != nil {
				return err
			}
			if senderErr != nil {
				return senderErr
			}
			if err := processAPIContactTx(ctx, tx, api, req.Recipient); err != nil {
				return &recipientProcessError{err}
			}
			data := apiLogDataU1(api, req.Recipient, req.Addresser, req.Attribs, sender.GenerateMessageID())
			return queueAPILogsU1Tx(ctx, tx, []g.Map{data})
		})
	}
	if err != nil {
		res.Code = u1SubmissionCode(err)
		res.SetError(err)
		return res, nil
	}
	res.SetSuccess(public.LangCtx(ctx, "Email sent successfully"))
	return res, nil
}

func apiLogDataU1(api *entity.ApiTemplates, recipient, addresser string, attribs map[string]string, messageID string) g.Map {
	return g.Map{"api_id": api.Id, "recipient": recipient, "message_id": strings.Trim(messageID, "<>"),
		"addresser": addresser, "status": 0, "error_message": "", "send_time": 0, "create_time": time.Now().Unix(), "attribs": attribs}
}

func queueAPILogsU1Tx(ctx context.Context, tx gdb.TX, rows []g.Map) error {
	if webhook.Enabled() {
		return webhook.QueueAPILogsTx(ctx, tx, rows)
	}
	for _, row := range rows {
		if err := suppression.CheckTx(ctx, tx, g.NewVar(row["recipient"]).String()); err != nil {
			return err
		}
		if _, err := tx.Ctx(ctx).Model("api_mail_logs").Insert(row); err != nil {
			return err
		}
	}
	return nil
}

func submitBatchU1(ctx context.Context, api *entity.ApiTemplates, req *v1.ApiMailBatchSendReq, recipients []string, addresser string) (*v1.ApiMailBatchSendRes, error) {
	res := &v1.ApiMailBatchSendRes{}
	queued := 0
	// Read sender configuration before taking any transaction lock. Delay its
	// error until policy checks, so an all-blocked batch still returns 1003.
	sender, senderErr := mail_service.NewEmailSenderWithLocal(addresser)
	if sender != nil {
		defer sender.Close()
	}
	err := g.DB().Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		blocked, err := suppression.GuardTx(ctx, tx, recipients)
		if err != nil {
			return err
		}
		rows := make([]g.Map, 0, len(recipients))
		for _, recipient := range recipients {
			if blocked[recipient] != nil {
				continue
			}
			if senderErr != nil {
				return senderErr
			}
			if err := processAPIContactTx(ctx, tx, api, recipient); err != nil {
				return &recipientProcessError{err}
			}
			row := apiLogDataU1(api, recipient, addresser, req.Attribs, sender.GenerateMessageID())
			rows = append(rows, row)
		}
		if len(rows) == 0 {
			return &suppression.ErrSuppressed{}
		}
		if err := queueAPILogsU1Tx(ctx, tx, rows); err != nil {
			return err
		}
		queued = len(rows)
		return nil
	})
	if err != nil {
		res.Code = u1SubmissionCode(err)
		res.SetError(err)
		return res, nil
	}
	res.SetSuccess(public.LangCtx(ctx, "Batch email send request accepted, {} emails queued", queued))
	return res, nil
}

// Generating an identifier needs no mailbox credentials or SMTP connection.
// Report sender validation only after deduplication and suppression, so a repeated
// ID always wins and a blocked address returns 1003 even if sender setup fails.
func recordBM1LogU1(ctx context.Context, api *entity.ApiTemplates, req *v1.ApiMailSendReq, externalID string) (okwhip.Identifiers, bool, error) {
	generator := mail_service.NewEmailSender()
	generator.Email = strings.TrimSpace(req.Addresser)
	messageID := strings.Trim(generator.GenerateMessageID(), "<>")
	// Credential lookup has its own connection; complete it before opening the
	// queue TX, but return its error only from Prepare after dedupe and policy.
	sender, senderErr := mail_service.NewEmailSenderWithLocal(req.Addresser)
	if sender != nil {
		defer sender.Close()
	}
	store := okwhip.PostgresStore{DB: g.DB(), Prepare: func(ctx context.Context, tx gdb.TX) error {
		if senderErr != nil {
			return senderErr
		}
		if err := processAPIContactTx(ctx, tx, api, req.Recipient); err != nil {
			return &recipientProcessError{err}
		}
		return nil
	}}
	return okwhip.Enqueue(ctx, store, okwhip.QueueMessage{APIID: api.Id, GroupID: api.GroupId,
		KeyFingerprint: okwhip.KeyFingerprint(req.ApiKey), Recipient: req.Recipient, Addresser: req.Addresser,
		Attribs: req.Attribs, ExternalID: externalID, MessageID: messageID, Now: time.Now()})
}
