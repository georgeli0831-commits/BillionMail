// Okwhip modification, 2026-11-28: BM1 queue adapter, never a mail transport.
package batch_mail

import (
	v1 "billionmail-core/api/batch_mail/v1"
	"billionmail-core/internal/model/entity"
	"billionmail-core/internal/service/mail_service"
	"billionmail-core/internal/service/okwhip"
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"errors"
	"strings"
	"time"

	"github.com/gogf/gf/v2/errors/gerror"
	"github.com/gogf/gf/v2/frame/g"
)

// A competing contact/group insert can win after the common helper's read.
// PostgreSQL waits for that transaction before reporting 23505, so one re-read
// uses the existing helper and still checks opt-out. This never retries a queue.
func concurrentContactCreation(err error) bool {
	var state interface{ SQLState() string }
	return err != nil && errors.As(gerror.Cause(err), &state) && state.SQLState() == "23505"
}

func recordBM1Log(ctx context.Context, apiTemplate *entity.ApiTemplates, req *v1.ApiMailSendReq, externalID string) (okwhip.Identifiers, bool, error) {
	if suppression.Enabled() {
		return recordBM1LogU1(ctx, apiTemplate, req, externalID)
	}
	// Keep the default-off sender validation and queue path unchanged.
	sender, err := mail_service.NewEmailSenderWithLocal(req.Addresser)
	if err != nil {
		return okwhip.Identifiers{}, false, err
	}
	defer sender.Close()
	messageID := strings.Trim(sender.GenerateMessageID(), "<>")
	return okwhip.Enqueue(ctx, okwhip.PostgresStore{DB: g.DB()}, okwhip.QueueMessage{
		APIID: apiTemplate.Id, GroupID: apiTemplate.GroupId, KeyFingerprint: okwhip.KeyFingerprint(req.ApiKey), Recipient: req.Recipient,
		Addresser: req.Addresser, Attribs: req.Attribs, ExternalID: externalID,
		MessageID: messageID, Now: time.Now(),
	})
}
