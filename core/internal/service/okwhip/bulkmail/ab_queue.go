package bulkmail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"regexp"
	"slices"
	"strings"
	"time"

	"billionmail-core/internal/service/okwhip/mailprovider"
	"billionmail-core/internal/service/okwhip/suppression"
	"github.com/gogf/gf/v2/database/gdb"
)

var (
	ErrABRejected   = errors.New("provider rejected this experiment delivery; it will not retry")
	abPostalPattern = regexp.MustCompile(`okwhip Wholesale(?:</strong>)?<br>\s*([^<>\r\n]+)</p>`)
)

func abCampaignHTML(source, postal string) (string, error) {
	const marker = "{{ UnsubscribeURL . }}"
	if strings.Count(source, marker) != 1 || strings.Contains(source, "__OKWHIP_U2_UNSUBSCRIBE_URL__") {
		return "", ErrCampaignTemplate
	}
	match := abPostalPattern.FindStringSubmatch(source)
	if len(match) != 2 || !sameABPostal(html.UnescapeString(match[1]), postal) {
		return "", ErrCampaignTemplate
	}
	content := strings.Replace(source, marker, "__OKWHIP_U2_UNSUBSCRIBE_URL__", 1)
	if strings.Contains(content, "{{") || strings.Contains(content, "[__") {
		return "", ErrCampaignTemplate
	}
	return content, nil
}

func sameABPostal(a, b string) bool {
	normalize := strings.NewReplacer(" ", "", "\n", "", "\r", "", "\t", "")
	return strings.EqualFold(normalize.Replace(a), normalize.Replace(b))
}

func abLoadRun(ctx context.Context, tx gdb.TX, actor, id int64) (gdb.Record, error) {
	query := "SELECT * FROM okwhip_bulk_ab_runs WHERE owner_id=? AND id=?"
	args := []any{actor, id}
	if id == 0 {
		// This is a one-off approval. Refreshing after closure must show its
		// receipt instead of offering to register another run.
		query = "SELECT * FROM okwhip_bulk_ab_runs WHERE owner_id=? ORDER BY id DESC LIMIT 1"
		args = []any{actor}
	}
	row, err := tx.Ctx(ctx).GetOne(query, args...)
	if err != nil {
		return nil, err
	}
	if row.IsEmpty() {
		return nil, ErrABRun
	}
	return row, nil
}

func abMembers(ctx context.Context, tx gdb.TX, id int64) ([]string, error) {
	rows, err := tx.Ctx(ctx).GetAll("SELECT position,email_norm FROM okwhip_bulk_ab_members WHERE run_id=? ORDER BY position", id)
	if err != nil {
		return nil, err
	}
	addresses := make([]string, 0, len(rows))
	for i, row := range rows {
		if row["position"].Int() != i+1 {
			return nil, ErrABRun
		}
		addresses = append(addresses, row["email_norm"].String())
	}
	return abEmailList(addresses)
}

func abValidateRun(ctx context.Context, tx gdb.TX, row gdb.Record, variant string) ([]string, error) {
	if row.IsEmpty() || row["closed_at"].Int64() != 0 || abNow().Unix() >= row["expires_at"].Int64() {
		return nil, ErrABRun
	}
	if abVariantIndex(variant) < 0 || (variant == "B" && row["a_only"].Bool()) {
		return nil, ErrABVariant
	}
	cohort, err := abCohort()
	if err != nil {
		return nil, err
	}
	addresses, err := abMembers(ctx, tx, row["id"].Int64())
	if err != nil {
		return nil, err
	}
	// Order binds the private first address to the one genuine canary.
	if !slices.Equal(addresses, cohort) {
		return nil, ErrABConfig
	}
	return addresses, nil
}

func abReceipts(ctx context.Context, tx gdb.TX, id int64, variant string) ([]ABReceipt, int64, error) {
	rows, err := tx.Ctx(ctx).GetAll(`SELECT m.position,m.email_norm,t.task_id,
 COALESCE(d.state,CASE WHEN ri.is_sent=3 THEN 'failed' WHEN q.recipient_id IS NULL THEN 'not_queued' ELSE 'queued' END) AS state,
 COALESCE(d.provider_id,'') AS provider_id,COALESCE(d.error_code,'') AS error_code,
 COALESCE(tracking.opened_at,0) AS opened_at, COALESCE(tracking.clicked_at,0) AS clicked_at,
 CASE WHEN d.state='accepted' THEN d.updated_at ELSE 0 END AS accepted_at
 FROM okwhip_bulk_ab_members m
 LEFT JOIN okwhip_bulk_ab_tasks t ON t.run_id=m.run_id AND t.variant=?
 LEFT JOIN okwhip_bulk_ab_recipients q ON q.run_id=m.run_id AND q.position=m.position AND q.email_norm=m.email_norm
 AND q.variant=t.variant AND q.task_id=t.task_id
 LEFT JOIN recipient_info ri ON ri.id=q.recipient_id AND ri.task_id=q.task_id
 LEFT JOIN okwhip_mail_https_dispatch d ON d.dispatch_key='campaign:'||q.task_id::text||':'||q.recipient_id::text
 LEFT JOIN LATERAL (
 SELECT MIN(first_seen_at) FILTER (WHERE event='open') AS opened_at,
 MIN(first_seen_at) FILTER (WHERE event='click') AS clicked_at
 FROM okwhip_inbox_ab_tracking WHERE q.variant='B' AND task_id=q.task_id AND recipient_id=q.recipient_id AND first_seen_at>0
 ) tracking ON TRUE
 WHERE m.run_id=? ORDER BY m.position`, variant, id)
	if err != nil {
		return nil, 0, err
	}
	receipts := make([]ABReceipt, 0, len(rows))
	var task int64
	for _, row := range rows {
		receipts = append(receipts, ABReceipt{Position: row["position"].Int(), Email: row["email_norm"].String(),
			State: row["state"].String(), ProviderID: row["provider_id"].String(), AcceptedAt: row["accepted_at"].Int64(),
			ErrorCode: row["error_code"].String(), OpenedAt: row["opened_at"].Int64(), ClickedAt: row["clicked_at"].Int64()})
		task = row["task_id"].Int64()
	}
	return receipts, task, nil
}

func abBNotBefore(receipts []ABReceipt) int64 {
	if len(receipts) != abCount {
		return 0
	}
	var latest int64
	for i, receipt := range receipts {
		if receipt.Position != i+1 || receipt.State != "accepted" || receipt.ProviderID == "" || receipt.AcceptedAt <= 0 {
			return 0
		}
		latest = max(latest, receipt.AcceptedAt)
	}
	// Ledger timestamps are integer seconds. Round toward a longer wait so
	// acceptance just before the next second still gets the full ten minutes.
	return latest + abWaitSeconds + 1
}

func GetAB(ctx context.Context, db gdb.DB, actor, id int64) (out ABRun, err error) {
	if db == nil || actor <= 0 || id < 0 {
		return out, ErrABRun
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	err = db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		row, err := abLoadRun(ctx, tx, actor, id)
		if err != nil {
			return err
		}
		out = ABRun{ID: row["id"].Int64(), AOnly: row["a_only"].Bool(), ConsentReference: row["consent_reference"].String(),
			CreatedAt: row["created_at"].Int64(), ExpiresAt: row["expires_at"].Int64(), ClosedAt: row["closed_at"].Int64(),
			CanaryVerifiedAt: row["canary_verified_at"].Int64(), CanaryProviderID: row["canary_provider_id"].String(),
			CanarySPF: row["canary_spf"].String(), CanaryDMARC: row["canary_dmarc"].String(), Variants: make([]ABVariantStatus, 0, 2)}
		if out.CanaryVerifiedAt > 0 {
			out.CanaryDKIM = "pass"
		}
		var content abPayload
		if err := json.Unmarshal(row["content"].Bytes(), &content); err != nil {
			return err
		}
		for i, variant := range [2]string{"A", "B"} {
			receipts, task, err := abReceipts(ctx, tx, out.ID, variant)
			if err != nil {
				return err
			}
			if i == 0 {
				if !out.AOnly {
					out.BNotBefore = abBNotBefore(receipts)
				}
				if len(receipts) == abCount && receipts[0].State == "accepted" {
					out.CanaryProviderID = receipts[0].ProviderID
				}
			}
			out.Variants = append(out.Variants, ABVariantStatus{
				Variant: variant, TaskID: task, TemplateSHA256: content.Templates[i].SHA256, Recipients: receipts})
		}
		return nil
	})
	if err != nil {
		return ABRun{}, err
	}
	return
}

func buildABPreview(ctx context.Context, tx gdb.TX, row gdb.Record, variant string) (out ABPreview, frozen FrozenCampaign, templateID int64, err error) {
	index := abVariantIndex(variant)
	if index == -1 || !campaignAvailable() {
		return out, frozen, 0, ErrCampaignPolicy
	}
	cohort, err := abValidateRun(ctx, tx, row, variant)
	if err != nil {
		return out, frozen, 0, err
	}
	if err = abCheckEligible(ctx, tx, cohort); err != nil {
		return out, frozen, 0, err
	}
	var payload abPayload
	if err = json.Unmarshal(row["content"].Bytes(), &payload); err != nil {
		return out, frozen, 0, err
	}
	current, err := abCurrentIdentity(payload.Sender.Email, payload.PostalAddress)
	if err != nil || current != payload.Sender {
		return out, frozen, 0, ErrCampaignPolicy
	}
	template := payload.Templates[index]
	if template.ID <= 0 || template.SHA256 != abTemplateHashes[index] {
		return out, frozen, 0, ErrCampaignTemplate
	}
	out = ABPreview{RunID: row["id"].Int64(), Variant: variant, TemplateSHA256: template.SHA256,
		Subject: template.Subject, Sender: current.Email, ReplyTo: current.ReplyTo, HTML: template.HTML,
		PostalAddress: payload.PostalAddress, Recipients: cohort, TrackOpen: index == 1, TrackClick: index == 1}
	if index == 1 {
		receipts, _, err := abReceipts(ctx, tx, out.RunID, "A")
		if err != nil {
			return ABPreview{}, frozen, 0, err
		}
		out.NotBefore = abBNotBefore(receipts)
	}
	frozen = FrozenCampaign{HTML: out.HTML, Sender: current, Subject: out.Subject, ABRunID: out.RunID, ABVariant: variant,
		TrackOpen: out.TrackOpen, TrackClick: out.TrackClick}
	raw, err := json.Marshal(struct {
		Preview ABPreview
		Content FrozenCampaign
	}{out, frozen})
	if err != nil {
		return ABPreview{}, FrozenCampaign{}, 0, err
	}
	out.Fingerprint = abHash(raw)
	return out, frozen, template.ID, nil
}

func ABDetails(ctx context.Context, db gdb.DB, actor, id int64, variant string) (out ABPreview, err error) {
	if db == nil || actor <= 0 || id <= 0 || abVariantIndex(variant) < 0 {
		return out, ErrABInput
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	err = db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := suppression.AcquireTx(ctx, tx); err != nil {
			return err
		}
		if err := lockAB(ctx, tx, true); err != nil {
			return err
		}
		row, err := abLoadRun(ctx, tx, actor, id)
		if err != nil {
			return err
		}
		out, _, _, err = buildABPreview(ctx, tx, row, variant)
		return err
	})
	if err != nil {
		return ABPreview{}, err
	}
	return
}

func QueueAB(ctx context.Context, db gdb.DB, actor int64, in ABConfirm) (out CampaignResult, err error) {
	if db == nil || actor <= 0 || in.RunID <= 0 || abVariantIndex(in.Variant) < 0 || !in.Confirmed || len(in.Fingerprint) != 64 {
		return out, ErrABInput
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	err = db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := suppression.AcquireTx(ctx, tx); err != nil {
			return err
		}
		if err := lockAB(ctx, tx, false); err != nil {
			return err
		}
		row, err := abLoadRun(ctx, tx, actor, in.RunID)
		if err != nil {
			return err
		}
		if _, err := abValidateRun(ctx, tx, row, in.Variant); err != nil {
			return err
		}
		existing, err := tx.Ctx(ctx).GetOne("SELECT task_id,fingerprint FROM okwhip_bulk_ab_tasks WHERE run_id=? AND variant=?", in.RunID, in.Variant)
		if err != nil {
			return err
		}
		if !existing.IsEmpty() {
			if existing["fingerprint"].String() != in.Fingerprint {
				return ErrCampaignChanged
			}
			out = CampaignResult{TaskID: existing["task_id"].Int64(), RecipientCount: abCount}
			return nil
		}
		preview, frozen, template, err := buildABPreview(ctx, tx, row, in.Variant)
		if err != nil {
			return err
		}
		if in.Variant == "B" && (row["canary_verified_at"].Int64() == 0 || preview.NotBefore == 0 || abNow().Unix() < preview.NotBefore) {
			return ErrABHeld
		}
		if preview.Fingerprint != in.Fingerprint {
			return ErrCampaignChanged
		}
		if err := mailprovider.CheckCampaignLimitTx(ctx, tx); err != nil {
			return err
		}
		taskID, err := insertManagedTask(ctx, tx, "AB-TEST-"+in.Variant, template, abCount, abNow().Unix(), &frozen)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(frozen)
		if err != nil {
			return err
		}
		if _, err := tx.Ctx(ctx).Exec(`INSERT INTO okwhip_bulk_ab_tasks (run_id,variant,task_id,fingerprint,frozen)
 VALUES (?,?,?,?,?::jsonb)`, in.RunID, in.Variant, taskID, preview.Fingerprint, string(raw)); err != nil {
			return err
		}
		for i, address := range preview.Recipients {
			item, err := tx.Ctx(ctx).GetOne("INSERT INTO recipient_info (task_id,recipient,message_id) VALUES (?,?,'') RETURNING id", taskID, address)
			if err != nil {
				return err
			}
			if _, err := tx.Ctx(ctx).Exec(`INSERT INTO okwhip_bulk_ab_recipients
 (run_id,variant,position,email_norm,task_id,recipient_id) VALUES (?,?,?,?,?,?)`,
				in.RunID, in.Variant, i+1, address, taskID, item["id"].Int64()); err != nil {
				return err
			}
		}
		out = CampaignResult{TaskID: taskID, RecipientCount: abCount}
		return nil
	})
	if err != nil {
		return CampaignResult{}, err
	}
	return
}

func checkABRecipient(ctx context.Context, tx gdb.TX, runID, taskID, itemID int64, variant, address string) error {
	row, err := tx.Ctx(ctx).GetOne("SELECT id,closed_at,expires_at,canary_verified_at,a_only FROM okwhip_bulk_ab_runs WHERE id=?", runID)
	if err != nil {
		return err
	}
	cohort, err := abValidateRun(ctx, tx, row, variant)
	if err != nil {
		return errors.Join(ErrABHeld, err)
	}
	// Serialize attempts for this recipient through the durable ledger write.
	// The ledger row itself must only be locked after the provider quota lock.
	membership, err := tx.Ctx(ctx).GetOne(`SELECT position FROM okwhip_bulk_ab_recipients
 WHERE run_id=? AND variant=? AND task_id=? AND recipient_id=? AND email_norm=? FOR UPDATE`, runID, variant, taskID, itemID, address)
	if err != nil {
		return err
	}
	position := membership["position"].Int()
	if position < 1 || position > abCount || cohort[position-1] != address {
		return ErrABHeld
	}
	if err := verifyManualSources(ctx, tx, []string{address}); err != nil {
		return err
	}
	if variant == "A" && position > 1 && row["canary_verified_at"].Int64() == 0 {
		return ErrABHeld
	}
	if variant == "B" {
		receipts, _, err := abReceipts(ctx, tx, runID, "A")
		if err != nil {
			return err
		}
		earliest := abBNotBefore(receipts)
		if row["canary_verified_at"].Int64() == 0 || earliest == 0 || abNow().Unix() < earliest {
			return ErrABHeld
		}
	}
	ledger, err := tx.Ctx(ctx).GetOne("SELECT state FROM okwhip_mail_https_dispatch WHERE dispatch_key=?", fmt.Sprintf("campaign:%d:%d", taskID, itemID))
	if err != nil {
		return err
	}
	switch ledger["state"].String() {
	case "rejected":
		return ErrABRejected
	case "sending", "unknown":
		if row["a_only"].Bool() {
			return ErrABHeld
		}
	}
	return nil
}
