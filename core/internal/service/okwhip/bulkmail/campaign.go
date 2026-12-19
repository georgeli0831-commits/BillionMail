package bulkmail

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"billionmail-core/internal/service/okwhip/abtracking"
	"billionmail-core/internal/service/okwhip/auditarchive"
	"billionmail-core/internal/service/okwhip/customerbatch"
	"billionmail-core/internal/service/okwhip/mailprovider"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/unsubscribe"
	"billionmail-core/internal/service/outboundpolicy"
	"github.com/gogf/gf/v2/database/gdb"
)

var (
	ErrCampaignChanged  = errors.New("campaign details changed after preview")
	ErrCampaignEmpty    = errors.New("no eligible recipients")
	ErrCampaignPolicy   = errors.New("campaign delivery is unavailable")
	ErrAlreadyQueued    = errors.New("a selected email has already been queued")
	ErrCampaignBudget   = errors.New("customer campaign allowance is exhausted")
	ErrCampaignTemplate = errors.New("campaign needs a supported HTML template")
)

const managedTaskPrefix = "okwhip_bulk_review_"

type CampaignInput struct {
	ReviewID      int64  `json:"review_id"`
	TemplateID    int64  `json:"template_id"`
	Subject       string `json:"subject"`
	Sender        string `json:"sender"`
	PostalAddress string `json:"postal_address"`
}

type CampaignConfirm struct {
	ReviewID      int64  `json:"review_id"`
	TemplateID    int64  `json:"template_id"`
	Subject       string `json:"subject"`
	Sender        string `json:"sender"`
	PostalAddress string `json:"postal_address"`
	Fingerprint   string `json:"fingerprint"`
	Confirmed     bool   `json:"confirmed"`
}

type CampaignPreview struct {
	BodyText         string                      `json:"body_text,omitempty"`
	QueueAllowed     bool                        `json:"queue_allowed"`
	QueueBlockReason string                      `json:"queue_block_reason"`
	ReviewID         int64                       `json:"review_id"`
	TemplateName     string                      `json:"template_name"`
	Sender           mailprovider.SenderIdentity `json:"sender"`
	Subject          string                      `json:"subject"`
	PostalAddress    string                      `json:"postal_address"`
	Recipients       []string                    `json:"recipients"`
	Fingerprint      string                      `json:"fingerprint"`
}

type CampaignResult struct {
	TaskID         int64 `json:"task_id"`
	RecipientCount int   `json:"recipient_count"`
}

type FrozenCampaign struct {
	HTML       string                      `json:"html"`
	Sender     mailprovider.SenderIdentity `json:"sender"`
	Subject    string                      `json:"subject"`
	GroupID    int                         `json:"group_id"`
	ABRunID    int64                       `json:"ab_run_id,omitempty"`
	ABVariant  string                      `json:"ab_variant,omitempty"`
	TrackOpen  bool                        `json:"track_open,omitempty"`
	TrackClick bool                        `json:"track_click,omitempty"`
}

func ManagedTask(name string) bool {
	return strings.HasPrefix(name, managedTaskPrefix) || name == "AB-TEST-A" || name == "AB-TEST-B"
}

func CampaignSchemaStatements() []string {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS okwhip_bulk_campaigns (
 review_id BIGINT PRIMARY KEY, task_id BIGINT UNIQUE NOT NULL, queued_by BIGINT NOT NULL,
 queued_at BIGINT NOT NULL, fingerprint TEXT NOT NULL, request_hash TEXT NOT NULL, recipient_count INT NOT NULL,
 frozen JSONB NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS okwhip_bulk_campaign_recipients (
 email TEXT PRIMARY KEY, task_id BIGINT NOT NULL REFERENCES okwhip_bulk_campaigns(task_id),
 recipient_id BIGINT UNIQUE NOT NULL)`,
	}
	statements = append(statements, abSchema...)
	return append(statements, abtracking.SchemaStatements()...)
}

func campaignEnabled() bool {
	return outboundpolicy.HTTPSRouteActive() && suppression.Enabled() && unsubscribe.Enabled() && unsubscribe.ValidateConfig() == nil
}

var campaignAvailable = campaignEnabled
var resolveCampaignSender = mailprovider.ResolveSender

func CampaignDetails(ctx context.Context, db gdb.DB, actor int64, in CampaignInput) (out CampaignPreview, err error) {
	if db == nil || actor <= 0 || !campaignAvailable() {
		return out, ErrCampaignPolicy
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	err = db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := suppression.AcquireTx(ctx, tx); err != nil {
			return err
		}
		if err := mailprovider.CampaignLimit(ctx, db); err != nil {
			return err
		}
		// Read the same gate in the same lock order as queue admission. Only
		// its two known A/B holds allow review to proceed without admission.
		var blockReason string
		switch err := abOrdinaryCampaignAllowed(ctx, tx); err {
		case nil:
		case ErrCampaignPolicy:
			if mailprovider.ABTestRestricted() {
				blockReason = "test_scope"
			} else {
				blockReason = "test_open"
			}
		default:
			return err
		}
		preview, frozen, err := buildCampaignContent(ctx, tx, actor, in)
		if err != nil {
			return err
		}
		// The fingerprint already covers the exact frozen HTML. This projection
		// is only for human review and is never taken back from the client.
		preview.BodyText, err = campaignBodyText(frozen.HTML)
		if err == nil {
			preview.QueueAllowed = blockReason == ""
			preview.QueueBlockReason = blockReason
			out = preview
		}
		return err
	})
	if err != nil {
		return CampaignPreview{}, err
	}
	return
}

func QueueCampaign(ctx context.Context, db gdb.DB, actor int64, in CampaignConfirm) (out CampaignResult, err error) {
	if db == nil || actor <= 0 || !in.Confirmed || in.ReviewID <= 0 || len(in.Fingerprint) != 64 {
		return out, ErrCampaignChanged
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	confirmBytes, err := json.Marshal(in)
	if err != nil {
		return out, err
	}
	hash := sha256.Sum256(confirmBytes)
	requestHash := hex.EncodeToString(hash[:])
	err = db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if e := suppression.AcquireTx(ctx, tx); e != nil {
			return e
		}
		if _, e := tx.Ctx(ctx).Exec("SELECT pg_advisory_xact_lock(?)", int64(0x4f4b57425051)); e != nil {
			return e
		}
		if e := abOrdinaryCampaignAllowed(ctx, tx); e != nil {
			return e
		}
		// Scope the idempotent replay too. A matching request never grants access.
		old, e := tx.Ctx(ctx).GetOne(`SELECT c.review_id IS NOT NULL AS queued,
 c.task_id,c.recipient_count,c.fingerprint,c.request_hash
 FROM okwhip_bulk_mail_reviews r LEFT JOIN okwhip_bulk_campaigns c ON c.review_id=r.id`+visibleReviewByID, in.ReviewID, actor)
		if e != nil {
			return e
		}
		if old.IsEmpty() {
			return ErrReviewNotFound
		}
		if old["queued"].Bool() {
			if old["fingerprint"].String() != in.Fingerprint || old["request_hash"].String() != requestHash {
				return ErrCampaignChanged
			}
			out = CampaignResult{TaskID: old["task_id"].Int64(), RecipientCount: old["recipient_count"].Int()}
			return nil
		}
		if !campaignAvailable() {
			return ErrCampaignPolicy
		}
		preview, frozen, e := buildCampaign(ctx, tx, actor, CampaignInput{
			ReviewID: in.ReviewID, TemplateID: in.TemplateID, Subject: in.Subject,
			Sender: in.Sender, PostalAddress: in.PostalAddress,
		})
		if e != nil {
			return e
		}
		if preview.Fingerprint != in.Fingerprint {
			return ErrCampaignChanged
		}
		if e := mailprovider.CheckCampaignLimitTx(ctx, tx); e != nil {
			return e
		}
		out, e = insertCampaign(ctx, tx, actor, in, preview, frozen, requestHash)
		return e
	})
	if err != nil {
		return CampaignResult{}, err
	}
	return
}

func buildCampaign(ctx context.Context, tx gdb.TX, actor int64, in CampaignInput) (CampaignPreview, FrozenCampaign, error) {
	if err := abOrdinaryCampaignAllowed(ctx, tx); err != nil {
		return CampaignPreview{}, FrozenCampaign{}, err
	}
	return buildCampaignContent(ctx, tx, actor, in)
}

// buildCampaignContent validates the review and its recipients. QueueCampaign
// must still use buildCampaign and enforce the live gate, including on replay.
func buildCampaignContent(ctx context.Context, tx gdb.TX, actor int64, in CampaignInput) (CampaignPreview, FrozenCampaign, error) {
	var out CampaignPreview
	var frozen FrozenCampaign
	subject := strings.TrimSpace(in.Subject)
	postal := strings.TrimSpace(in.PostalAddress)
	if in.ReviewID <= 0 || in.TemplateID <= 0 || !validCampaignText(subject, 1, 220) ||
		!validCampaignText(postal, 10, 600) || len(in.Sender) > 320 {
		return out, frozen, ErrCampaignChanged
	}
	sender, err := resolveCampaignSender(in.Sender)
	if err != nil {
		return out, frozen, ErrCampaignPolicy
	}
	row, err := tx.Ctx(ctx).GetOne(visibleReviewQuery, in.ReviewID, actor)
	if err != nil {
		return out, frozen, err
	}
	review, err := reviewFromRow(row)
	if err != nil {
		return out, frozen, err
	}
	if review.BatchID != review.Snapshot.BatchID {
		return out, frozen, ErrCampaignChanged
	}
	emails := make([]string, 0, len(review.Snapshot.Rows))
	delivery := make([]string, 0, len(review.Snapshot.Rows))
	for _, row := range review.Snapshot.Rows {
		if row.Status == StatusEligible {
			key, err := suppression.Normalize("email", row.DeliveryAddress)
			if err != nil || key != row.Email {
				return out, frozen, ErrCampaignChanged
			}
			emails = append(emails, row.Email)
			delivery = append(delivery, row.DeliveryAddress)
		}
	}
	if len(emails) == 0 {
		return out, frozen, ErrCampaignEmpty
	}
	if err := verifyCampaignRecipients(ctx, tx, emails); err != nil {
		return out, frozen, err
	}
	if review.BatchID == 0 {
		err = verifyManualSources(ctx, tx, emails)
	} else {
		err = verifyCampaignSources(ctx, tx, review.Snapshot.Rows)
	}
	if err != nil {
		return out, frozen, err
	}
	if err := campaignBudget(ctx, tx, len(emails), time.Now().UTC()); err != nil {
		return out, frozen, err
	}
	tpl, err := tx.Ctx(ctx).GetOne("SELECT temp_name,content FROM email_templates WHERE id=?", in.TemplateID)
	if err != nil {
		return out, frozen, err
	}
	body := tpl["content"].String()
	body, err = campaignHTML(body, postal)
	if err != nil {
		return out, frozen, err
	}
	// This footer is fixed before confirmation and uses the one-click URL
	// issued for each individual recipient by the normal campaign dispatcher.
	frozen = FrozenCampaign{Sender: sender, Subject: subject, HTML: body}
	out = CampaignPreview{
		ReviewID: review.ID, TemplateName: tpl["temp_name"].String(), Sender: sender,
		Subject: subject, PostalAddress: postal, Recipients: delivery,
	}
	// Keep the original digest wire format, including the empty fingerprint.
	// Neither rendered text nor transient admission status is frozen content.
	type digestDetails struct {
		ReviewID      int64                       `json:"review_id"`
		TemplateName  string                      `json:"template_name"`
		Sender        mailprovider.SenderIdentity `json:"sender"`
		Subject       string                      `json:"subject"`
		PostalAddress string                      `json:"postal_address"`
		Recipients    []string                    `json:"recipients"`
		Fingerprint   string                      `json:"fingerprint"`
	}
	digest, err := json.Marshal(struct {
		Input   CampaignInput
		Details digestDetails
		Content FrozenCampaign
	}{in, digestDetails{
		ReviewID: out.ReviewID, TemplateName: out.TemplateName, Sender: out.Sender,
		Subject: out.Subject, PostalAddress: out.PostalAddress, Recipients: out.Recipients,
	}, frozen})
	if err != nil {
		return CampaignPreview{}, FrozenCampaign{}, err
	}
	hash := sha256.Sum256(digest)
	out.Fingerprint = hex.EncodeToString(hash[:])
	return out, frozen, nil
}

func campaignHTML(body, postal string) (string, error) {
	const unsubscribeURL = "__OKWHIP_U2_UNSUBSCRIBE_URL__"
	if strings.TrimSpace(body) == "" || len(body) > 256<<10 {
		return "", ErrCampaignTemplate
	}
	body = strings.NewReplacer("{{ UnsubscribeURL . }}", unsubscribeURL, "__UNSUBSCRIBE_URL__", unsubscribeURL).Replace(body)
	if strings.Contains(body, "{{") || strings.Contains(body, "[__") {
		return "", ErrCampaignTemplate
	}
	footer := `<p>` + html.EscapeString(postal) + ` · <a href="` + unsubscribeURL + `">Unsubscribe</a></p>`
	if index := strings.LastIndex(strings.ToLower(body), "</body>"); index >= 0 {
		return body[:index] + footer + body[index:], nil
	}
	return body + footer, nil
}

func verifyCampaignRecipients(ctx context.Context, tx gdb.TX, emails []string) error {
	blocked, err := suppression.GuardTx(ctx, tx, emails)
	if err != nil {
		return err
	}
	consents, err := LookupConsentTx(ctx, tx, emails)
	if err != nil {
		return err
	}
	history, err := lookupHistoryQuery(ctx, tx.Ctx(ctx), emails)
	if err != nil {
		return err
	}
	for _, address := range emails {
		if blocked[address] != nil || !consents[address].Granted() || history[address].PositiveSend || history[address].PendingOrUnknown {
			return ErrCampaignChanged
		}
		row, err := tx.Ctx(ctx).GetOne("SELECT email FROM okwhip_bulk_campaign_recipients WHERE email=?", address)
		if err != nil {
			return err
		}
		if !row.IsEmpty() {
			return ErrAlreadyQueued
		}
	}
	return nil
}

func verifyCampaignSources(ctx context.Context, tx gdb.TX, rows []PreviewRow) error {
	selected := make(map[int64]bool, len(rows))
	companies := make([]customerbatch.CompanyReference, 0, len(rows))
	for _, row := range rows {
		if row.Status != StatusEligible {
			continue
		}
		for _, id := range row.CompanyIDs {
			if !selected[id] {
				selected[id] = true
				companies = append(companies, customerbatch.CompanyReference{ID: id})
			}
		}
	}
	archive, err := auditarchive.PresentTX(tx.Ctx(ctx))
	if err != nil {
		return err
	}
	current, _, err := queryPreviewCandidates(archive, companies, tx.Ctx(ctx).GetAll)
	if err != nil {
		return err
	}
	safe := make(map[string]string, len(current))
	for _, row := range current {
		if row.blockReason == "" && !row.allArchived {
			safe[row.email] = row.deliveryAddress
		}
	}
	for _, row := range rows {
		if row.Status == StatusEligible && safe[row.Email] != row.DeliveryAddress {
			return ErrCampaignChanged
		}
	}
	return nil
}

// At admission, include the outstanding queue, even if it predates the
// current limit. At dispatch, only count actual attempts so an oversized
// legacy queue can drain. A/B runs share the provider but have their own
// admission and can remain closed with unsent recipients.
func campaignUsage(ctx context.Context, tx gdb.TX, day, month time.Time, pending bool, dispatch string) (gdb.Record, error) {
	return tx.Ctx(ctx).GetOne(`SELECT
 COUNT(*) FILTER (WHERE (m.queued AND r.is_sent IN (0,2)) OR d.updated_at>=?) AS daily,
 COUNT(*) FILTER (WHERE (m.queued AND r.is_sent IN (0,2)) OR d.updated_at>=?) AS monthly
 FROM (
   SELECT task_id,recipient_id,CAST(? AS BOOLEAN) AS queued FROM okwhip_bulk_campaign_recipients
   UNION ALL
   SELECT task_id,recipient_id,FALSE FROM okwhip_bulk_ab_recipients
 ) m
 LEFT JOIN recipient_info r ON r.id=m.recipient_id AND r.task_id=m.task_id
 LEFT JOIN okwhip_mail_https_dispatch d ON
   d.dispatch_key='campaign:'||m.task_id::text||':'||m.recipient_id::text
   AND d.dispatch_key<>? AND d.state IN ('accepted','sending','unknown')`, day.Unix(), month.Unix(), pending, dispatch)
}

func campaignBudget(ctx context.Context, tx gdb.TX, requested int, now time.Time) error {
	day, month := mailprovider.UTCQuotaWindows(now)
	usage, err := campaignUsage(ctx, tx, day, month, true, "")
	if err != nil {
		return err
	}
	if usage["daily"].Int()+requested > mailprovider.ManagedCampaignDailyLimit ||
		usage["monthly"].Int()+requested > mailprovider.ManagedCampaignMonthlyLimit {
		return ErrCampaignBudget
	}
	return nil
}

// CheckCampaignDispatchLimit runs after recipient checks in the transaction
// that records the attempt. The provider quota lock serializes the local
// count with other workers even when Resend returns no usage headers.
func CheckCampaignDispatchLimit(ctx context.Context, tx gdb.TX, dispatch string) error {
	return dispatchLimit(ctx, tx, dispatch, true)
}

// PreflightDispatchLimit avoids signing unused links while a local quota
// is full. Only the final durable dispatch may reserve a cross-day replay.
func PreflightDispatchLimit(ctx context.Context, tx gdb.TX, dispatch string) error {
	return dispatchLimit(ctx, tx, dispatch, false)
}

func dispatchLimit(ctx context.Context, tx gdb.TX, dispatch string, reserve bool) error {
	if err := mailprovider.CheckCampaignLimitTx(ctx, tx); err != nil {
		return err
	}
	now := time.Now()
	day, month := mailprovider.UTCQuotaWindows(now)
	usage, err := campaignUsage(ctx, tx, day, month, false, dispatch)
	if err != nil {
		return &suppression.LookupError{Err: err}
	}
	if usage["monthly"].Int() >= mailprovider.ManagedCampaignMonthlyLimit {
		return &mailprovider.LimitError{Kind: "monthly_quota_reserved", RetryAt: month.AddDate(0, 1, 0)}
	}
	if usage["daily"].Int() >= mailprovider.ManagedCampaignDailyLimit {
		return &mailprovider.LimitError{Kind: "daily_quota_reserved", RetryAt: day.AddDate(0, 0, 1)}
	}
	if !reserve {
		return nil
	}
	// begin() preserves the original attempt and idempotency key on replay.
	// Reserve a slot when replaying an unresolved attempt across midnight.
	// A refused replay rolls back this update along with its ledger transaction.
	if _, err := tx.Ctx(ctx).Exec(`UPDATE okwhip_mail_https_dispatch SET updated_at=?
 WHERE dispatch_key=? AND state IN ('sending','unknown') AND updated_at<?`, now.Unix(), dispatch, day.Unix()); err != nil {
		return &suppression.LookupError{Err: err}
	}
	return nil
}

func insertManagedTask(ctx context.Context, tx gdb.TX, name string, templateID int64, count int, now int64, frozen *FrozenCampaign) (int64, error) {
	const groupName = "OK Whip marketing opt-outs"
	if _, err := tx.Ctx(ctx).Exec(`INSERT INTO bm_contact_groups(name) VALUES (?) ON CONFLICT (name) DO NOTHING`, groupName); err != nil {
		return 0, err
	}
	group, err := tx.Ctx(ctx).GetOne(`SELECT id FROM bm_contact_groups WHERE name=?`, groupName)
	if err != nil || group["id"].Int() <= 0 {
		return 0, errors.Join(ErrCampaignPolicy, err)
	}
	frozen.GroupID = group["id"].Int()
	trackOpen, trackClick := 0, 0
	if frozen.TrackOpen {
		trackOpen = 1
	}
	if frozen.TrackClick {
		trackClick = 1
	}
	task, err := tx.Ctx(ctx).GetOne(`INSERT INTO email_tasks
 (task_name,addresser,subject,full_name,recipient_count,template_id,unsubscribe,threads,track_open,track_click,start_time,active,group_id)
 VALUES (?,?,?,?,?,?,1,1,?,?,?,1,?) RETURNING id`, name, frozen.Sender.Email, frozen.Subject,
		frozen.Sender.DisplayName, count, templateID, trackOpen, trackClick, now, frozen.GroupID)
	if err != nil {
		return 0, err
	}
	return task["id"].Int64(), nil
}

func insertCampaign(ctx context.Context, tx gdb.TX, actor int64, in CampaignConfirm, preview CampaignPreview, frozen FrozenCampaign, requestHash string) (CampaignResult, error) {
	now := time.Now().Unix()
	id, err := insertManagedTask(ctx, tx, managedTaskPrefix+strconv.FormatInt(in.ReviewID, 10), in.TemplateID, len(preview.Recipients), now, &frozen)
	if err != nil {
		return CampaignResult{}, err
	}
	raw, err := json.Marshal(frozen)
	if err != nil {
		return CampaignResult{}, err
	}
	if _, err = tx.Ctx(ctx).Exec(`INSERT INTO okwhip_bulk_campaigns
 (review_id,task_id,queued_by,queued_at,fingerprint,request_hash,recipient_count,frozen) VALUES (?,?,?,?,?,?,?,?::jsonb)`,
		in.ReviewID, id, actor, now, preview.Fingerprint, requestHash, len(preview.Recipients), string(raw)); err != nil {
		return CampaignResult{}, err
	}
	for _, address := range preview.Recipients {
		key, err := suppression.Normalize("email", address)
		if err != nil {
			return CampaignResult{}, err
		}
		row, err := tx.Ctx(ctx).GetOne(`INSERT INTO recipient_info (task_id,recipient,message_id) VALUES (?,?,'') RETURNING id`, id, address)
		if err != nil {
			return CampaignResult{}, err
		}
		if _, err = tx.Ctx(ctx).Exec(`INSERT INTO okwhip_bulk_campaign_recipients(email,task_id,recipient_id) VALUES (?,?,?)`,
			key, id, row["id"].Int64()); err != nil {
			return CampaignResult{}, err
		}
	}
	return CampaignResult{TaskID: id, RecipientCount: len(preview.Recipients)}, nil
}

func LoadFrozenCampaign(ctx context.Context, db gdb.DB, id int64) (out FrozenCampaign, err error) {
	row, err := db.GetOne(ctx, `SELECT frozen FROM okwhip_bulk_campaigns WHERE task_id=?
 UNION ALL SELECT t.frozen FROM okwhip_bulk_ab_tasks t JOIN okwhip_bulk_ab_runs r ON t.run_id=r.id
 WHERE t.task_id=? AND r.closed_at=0 AND (NOT r.a_only OR t.variant='A')`, id, id)
	if err != nil {
		return out, err
	}
	if row.IsEmpty() {
		return out, ErrCampaignPolicy
	}
	err = json.Unmarshal(row["frozen"].Bytes(), &out)
	return
}

func CheckCampaignRecipient(ctx context.Context, tx gdb.TX, taskID, itemID int64, email string) error {
	if !campaignAvailable() {
		return ErrCampaignPolicy
	}
	if err := suppression.CheckTx(ctx, tx, email); err != nil {
		return err
	}
	key, err := suppression.Normalize("email", email)
	if err != nil {
		return err
	}
	if err := lockAB(ctx, tx, true); err != nil {
		return err
	}
	experiment, err := tx.Ctx(ctx).GetOne("SELECT run_id,variant FROM okwhip_bulk_ab_tasks WHERE task_id=?", taskID)
	if err != nil {
		return err
	}
	if !experiment.IsEmpty() {
		return checkABRecipient(ctx, tx, experiment["run_id"].Int64(), taskID, itemID, experiment["variant"].String(), key)
	}
	if err := abOrdinaryCampaignAllowed(ctx, tx); err != nil {
		return err
	}
	consents, err := LookupConsentTx(ctx, tx, []string{key})
	if err != nil {
		return err
	}
	row, err := tx.Ctx(ctx).GetOne("SELECT email FROM okwhip_bulk_campaign_recipients WHERE task_id=? AND recipient_id=? AND email=?", taskID, itemID, key)
	if err != nil {
		return err
	}
	if row.IsEmpty() || !consents[key].Granted() {
		return &suppression.ErrSuppressed{Recipient: email, Entry: suppression.Entry{Kind: "campaign", Value: "consent_withdrawn_or_missing"}}
	}
	return nil
}

func validCampaignText(value string, min, max int) bool {
	n := utf8.RuneCountInString(value)
	return n >= min && n <= max && strings.IndexFunc(value, unicode.IsControl) < 0
}
