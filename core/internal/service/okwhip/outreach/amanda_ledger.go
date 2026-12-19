package outreach

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"time"

	"billionmail-core/internal/service/brokerhttp"
	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/mailhealth"
	"billionmail-core/internal/service/okwhip/outreachpolicy"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"billionmail-core/internal/service/okwhip/unsubscribe"
	"github.com/gogf/gf/v2/database/gdb"
)

const amandaOwnerEnv = "BILLIONMAIL_OKWHIP_AMANDA_OWNER_ID"

type amandaSnapshot struct {
	limitVersion int64
	now          time.Time
	actor        int64
	status       AmandaStatus
	review       bulkmail.Review
	box          mailbox
}

func (a *amandaSnapshot) load(ctx context.Context, tx gdb.TX, id int64) error {
	st := &a.status
	*st = AmandaStatus{Sender: outreachsmtp.AmandaEmail, DisplayName: outreachsmtp.AmandaDisplayName, ReplyTo: outreachsmtp.AmandaEmail,
		Company: outreachsmtp.AmandaCompany, PostalAddress: outreachsmtp.AmandaPostal, Receipts: []AmandaReceipt{}}
	if id > 0 {
		review, err := bulkmail.DirectReviewTx(ctx, tx, a.actor, id)
		if err != nil {
			return ErrSelection
		}
		a.review = review
		rows, err := tx.Ctx(ctx).GetAll(`SELECT reference,state,evidence->>'delivery_address' AS recipient
  FROM okwhip_outreach_deliveries WHERE mailbox=? AND actor=? AND evidence->>'amanda_review_id'=? ORDER BY id`, st.Sender, a.actor, strconv.FormatInt(id, 10))
		if err != nil {
			return err
		}
		for _, r := range rows {
			st.Receipts = append(st.Receipts, AmandaReceipt{Recipient: r["recipient"].String(), State: r["state"].String(), Reference: r["reference"].String()})
		}
	}

	row, err := tx.Ctx(ctx).GetOne("SELECT email,name,credential,active,limits FROM okwhip_outreach_mailboxes WHERE email=? FOR UPDATE", st.Sender)
	if err != nil {
		return err
	}
	box := &a.box
	box.email = row["email"].String()
	box.name = row["name"].String()
	box.credential = row["credential"].String()
	if box.email != st.Sender || box.name != "Amanda" || row["active"].Bool() || outreachsmtp.ProviderOf(box.credential) != outreachsmtp.ProviderAliyun ||
		outreachsmtp.CheckCredential(st.Sender, box.credential) != nil || json.Unmarshal(row["limits"].Bytes(), &box.limits) != nil || outreachpolicy.ValidateLimits(box.limits) != nil {
		st.BlockReason = "请在发件设置核对 Amanda 的阿里邮箱、姓名、专用密码和额度。"
		return nil
	}

	usage, err := tx.Ctx(ctx).GetOne(`SELECT MIN(scheduled_at) AS first_at, COUNT(*) FILTER (WHERE scheduled_at>=? OR sent_at>=?) AS used,
 BOOL_OR(state IN ('sending','unknown')) AS pending FROM okwhip_outreach_deliveries WHERE mailbox=?`,
		a.now.Truncate(24*time.Hour).Unix(), a.now.Truncate(24*time.Hour).Unix(), st.Sender)
	if err != nil {
		return err
	}
	st.DailyLimit = outreachpolicy.AmandaLimit(usage["first_at"].Int64(), a.now, box.limits)
	policy, err := tx.Ctx(ctx).GetOne("SELECT id,daily_limit FROM okwhip_amanda_limits ORDER BY id DESC LIMIT 1")
	if err != nil {
		return err
	}
	a.limitVersion = policy["id"].Int64()
	st.CustomLimit = policy["daily_limit"].Int()
	if st.CustomLimit > 0 {
		st.DailyLimit = st.CustomLimit
	}
	st.CanSetLimit = outreachsmtp.AmandaEnabled() && os.Getenv(amandaOwnerEnv) == strconv.FormatInt(a.actor, 10)
	st.Remaining = max(0, st.DailyLimit-usage["used"].Int())
	ab, err := tx.Ctx(ctx).GetOne("SELECT id FROM okwhip_bulk_ab_runs WHERE closed_at=0 LIMIT 1")
	if err != nil {
		return err
	}

	switch {
	case usage["pending"].Bool():
		st.BlockReason = "上一封仍在发送或结果不明，请先到邮件总览核对回执，切勿重发。"
	case !ab.IsEmpty() || os.Getenv("OKWHIP_AB_TEST_RECIPIENTS") != "":
		st.BlockReason = "后台仍处于自测保护中，只可预览，不能向客户发送。"
	case !outreachsmtp.AmandaEnabled() || !brokerhttp.Enabled() ||
		os.Getenv("BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED") != "true" || os.Getenv("BILLIONMAIL_OKWHIP_OUTREACH_BROKER_TOKEN_FILE") == "" ||
		!unsubscribe.Enabled() || unsubscribe.ValidateConfig() != nil || strings.TrimSuffix(os.Getenv(unsubscribe.PublicOriginEnv), "/") != "https://console.okwhipwholesale.com":
		st.BlockReason = "Amanda 客户外发未开放，当前只能预览。"
	case os.Getenv(amandaOwnerEnv) != strconv.FormatInt(a.actor, 10):
		st.BlockReason = "只有指定的负责人可以确认发送。"
	case st.Remaining == 0:
		st.BlockReason = "今日可用额度为零，请核对限额或改日重新审核。"
	default:
		if err := mailhealth.CheckOutreach(ctx, tx, st.Sender); err != nil {
			if !errors.Is(err, mailhealth.ErrHeld) {
				return err
			}
			st.BlockReason = ErrPaused.Error()
		} else {
			st.Enabled = true
		}
	}
	return nil
}
