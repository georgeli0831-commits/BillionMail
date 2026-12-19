package bulkmail

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"billionmail-core/internal/service/okwhip/mailprovider"
	"billionmail-core/internal/service/okwhip/suppression"
	"github.com/gogf/gf/v2/database/gdb"
)

const (
	abCohortEnv   = "OKWHIP_AB_TEST_RECIPIENTS"
	abCount       = 5
	abWaitSeconds = 600
	abLock        = int64(0x4f4b57414231)
	abSubject     = "Quick question about cream chargers for your kitchen"
)

var (
	ErrABConfig      = errors.New("the private five-address A/B cohort is unavailable")
	ErrABHeld        = errors.New("experiment dispatch is held pending the required acceptance or verification")
	ErrABProof       = errors.New("the canary lacks matching Gmail authentication and signed one-click headers")
	ErrABRun         = errors.New("the experiment run is unavailable")
	ErrABVariant     = errors.New("the selected variant is outside this run's consent")
	ErrABInput       = errors.New("the experiment needs confirmed consent and its exact approved cohort and templates")
	abNow            = time.Now
	abSettings       = mailprovider.GetSettings
	abTemplateHashes = [2]string{
		"81ac205bf6bbfc56374d4a43a723b00ffcd38b1b1eae38a21550226103d9ae2f",
		"c6b2867ce98955906468b39145870593f5a312c2939b08dd60f662b55014111c",
	}
)

type ABPrepareInput struct {
	Recipients       []string `json:"recipients"`
	ConsentReference string   `json:"consent_reference"`
	Confirmed        bool     `json:"confirmed"`
	TemplateAID      int64    `json:"template_a_id"`
	TemplateBID      int64    `json:"template_b_id"`
	Sender           string   `json:"sender"`
	PostalAddress    string   `json:"postal_address"`
	IdempotencyKey   string   `json:"idempotency_key"`
	// Preserve old two-version request hashes while binding the new scope.
	AOnly bool `json:"a_only,omitempty"`
}

type ABConfirm struct {
	RunID       int64  `json:"run_id"`
	Variant     string `json:"variant"`
	Fingerprint string `json:"fingerprint"`
	Confirmed   bool   `json:"confirmed"`
}

type ABProof struct {
	RunID          int64  `json:"run_id"`
	ProviderID     string `json:"provider_id"`
	ProofReference string `json:"proof_reference"`
	Confirmed      bool   `json:"confirmed"`
	Headers        string `json:"headers"`
}

type ABRun struct {
	ID               int64             `json:"id"`
	AOnly            bool              `json:"a_only"`
	ConsentReference string            `json:"consent_reference"`
	CreatedAt        int64             `json:"created_at"`
	ExpiresAt        int64             `json:"expires_at"`
	ClosedAt         int64             `json:"closed_at"`
	CanaryVerifiedAt int64             `json:"canary_verified_at"`
	CanaryProviderID string            `json:"canary_provider_id"`
	CanarySPF        string            `json:"canary_spf,omitempty"`
	CanaryDKIM       string            `json:"canary_dkim,omitempty"`
	CanaryDMARC      string            `json:"canary_dmarc,omitempty"`
	BNotBefore       int64             `json:"b_not_before"`
	Variants         []ABVariantStatus `json:"variants"`
}

type ABVariantStatus struct {
	Variant        string      `json:"variant"`
	TaskID         int64       `json:"task_id"`
	TemplateSHA256 string      `json:"template_sha256"`
	Recipients     []ABReceipt `json:"recipients"`
}

type ABReceipt struct {
	Position   int    `json:"position"`
	Email      string `json:"email"`
	State      string `json:"state"`
	ProviderID string `json:"provider_id"`
	AcceptedAt int64  `json:"accepted_at"`
	ErrorCode  string `json:"error_code,omitempty"`
	OpenedAt   int64  `json:"opened_at,omitempty"`
	ClickedAt  int64  `json:"clicked_at,omitempty"`
}

type ABPreview struct {
	RunID          int64    `json:"run_id"`
	Variant        string   `json:"variant"`
	Fingerprint    string   `json:"fingerprint"`
	TemplateSHA256 string   `json:"template_sha256"`
	Subject        string   `json:"subject"`
	Sender         string   `json:"sender"`
	ReplyTo        string   `json:"reply_to"`
	HTML           string   `json:"html"`
	PostalAddress  string   `json:"postal_address"`
	Recipients     []string `json:"recipients"`
	NotBefore      int64    `json:"not_before"`
	TrackOpen      bool     `json:"track_open"`
	TrackClick     bool     `json:"track_click"`
}

type abTemplate struct {
	ID      int64
	SHA256  string
	HTML    string
	Subject string
}

type abPayload struct {
	Sender        mailprovider.SenderIdentity
	PostalAddress string
	Templates     [2]abTemplate
}

var abSchema = []string{
	`CREATE TABLE IF NOT EXISTS okwhip_bulk_ab_runs (
 id BIGSERIAL PRIMARY KEY, owner_id BIGINT NOT NULL, idempotency_key TEXT NOT NULL, request_hash TEXT NOT NULL,
 consent_reference TEXT NOT NULL, created_at BIGINT NOT NULL, expires_at BIGINT NOT NULL,
 closed_at BIGINT NOT NULL DEFAULT 0, canary_verified_at BIGINT NOT NULL DEFAULT 0,
 canary_provider_id TEXT NOT NULL DEFAULT '', proof_reference TEXT NOT NULL DEFAULT '',
 proof_hash TEXT NOT NULL DEFAULT '', canary_spf TEXT NOT NULL DEFAULT '', canary_dmarc TEXT NOT NULL DEFAULT '',
 content JSONB NOT NULL, UNIQUE (owner_id,idempotency_key))`,
	// Pre-existing runs were approved for both variants. Never infer a new
	// scope from current UI settings or the number of tasks.
	`ALTER TABLE okwhip_bulk_ab_runs
 ADD COLUMN IF NOT EXISTS a_only BOOLEAN NOT NULL DEFAULT FALSE,
 ADD COLUMN IF NOT EXISTS closed_by BIGINT`,
	`CREATE UNIQUE INDEX IF NOT EXISTS okwhip_bulk_ab_one_open ON okwhip_bulk_ab_runs ((1)) WHERE closed_at=0`,
	`CREATE TABLE IF NOT EXISTS okwhip_bulk_ab_members (
 run_id BIGINT NOT NULL REFERENCES okwhip_bulk_ab_runs(id), position SMALLINT NOT NULL CHECK(position BETWEEN 1 AND 5),
 email_norm TEXT NOT NULL, PRIMARY KEY(run_id,position), UNIQUE(run_id,email_norm), UNIQUE(run_id,position,email_norm))`,
	`CREATE TABLE IF NOT EXISTS okwhip_bulk_ab_tasks (
 run_id BIGINT NOT NULL REFERENCES okwhip_bulk_ab_runs(id), variant TEXT NOT NULL CHECK(variant IN ('A','B')),
 task_id BIGINT NOT NULL UNIQUE, fingerprint TEXT NOT NULL, frozen JSONB NOT NULL, PRIMARY KEY(run_id,variant),
 UNIQUE(run_id,variant,task_id))`,
	`CREATE TABLE IF NOT EXISTS okwhip_bulk_ab_recipients (
 run_id BIGINT NOT NULL, variant TEXT NOT NULL, position SMALLINT NOT NULL, email_norm TEXT NOT NULL,
 task_id BIGINT NOT NULL, recipient_id BIGINT NOT NULL UNIQUE, PRIMARY KEY(run_id,variant,position),
 FOREIGN KEY(run_id,position,email_norm) REFERENCES okwhip_bulk_ab_members(run_id,position,email_norm),
 FOREIGN KEY(run_id,variant,task_id) REFERENCES okwhip_bulk_ab_tasks(run_id,variant,task_id))`,
}

func abVariantIndex(variant string) int {
	switch variant {
	case "A":
		return 0
	case "B":
		return 1
	default:
		return -1
	}
}

func abEmailList(addresses []string) ([]string, error) {
	if len(addresses) != abCount {
		return nil, ErrABConfig
	}
	result := make([]string, 0, abCount)
	for _, raw := range addresses {
		address, err := suppression.Normalize("email", raw)
		if err != nil || slices.Contains(result, address) {
			return nil, ErrABConfig
		}
		result = append(result, address)
	}
	return result, nil
}

func abCohort() ([]string, error) {
	cohort, err := mailprovider.ABTestCohort()
	if err != nil || len(cohort) != abCount {
		return nil, ErrABConfig
	}
	return cohort, nil
}

func ABConfigured() bool {
	_, err := abCohort()
	return err == nil
}

func abOrdinaryCampaignAllowed(ctx context.Context, tx gdb.TX) error {
	// Even malformed nonempty configuration must fail closed. Removing it alone
	// also cannot release ordinary campaigns while a run is still open.
	if mailprovider.ABTestRestricted() {
		return ErrCampaignPolicy
	}
	if err := lockAB(ctx, tx, true); err != nil {
		return err
	}
	row, err := tx.Ctx(ctx).GetOne("SELECT id FROM okwhip_bulk_ab_runs WHERE closed_at=0")
	if err != nil {
		return err
	}
	if !row.IsEmpty() {
		return ErrCampaignPolicy
	}
	return nil
}

func lockAB(ctx context.Context, tx gdb.TX, shared bool) error {
	query := "SELECT pg_advisory_xact_lock(?)"
	if shared {
		query = "SELECT pg_advisory_xact_lock_shared(?)"
	}
	_, err := tx.Ctx(ctx).Exec(query, abLock)
	return err
}

func sameABCohort(a, b []string) bool {
	if len(a) != abCount || len(b) != abCount {
		return false
	}
	for _, address := range a {
		if !slices.Contains(b, address) {
			return false
		}
	}
	return true
}

func abHash(value []byte) string {
	digest := sha256.Sum256(value)
	return hex.EncodeToString(digest[:])
}

func abCurrentIdentity(email, postal string) (mailprovider.SenderIdentity, error) {
	settings, err := abSettings()
	if err != nil || settings.PostalAddress == "" || strings.TrimSpace(postal) != strings.TrimSpace(settings.PostalAddress) {
		return mailprovider.SenderIdentity{}, ErrCampaignPolicy
	}
	identity, err := resolveCampaignSender(email)
	if err != nil || !identity.ReplyConfirmed {
		return mailprovider.SenderIdentity{}, ErrCampaignPolicy
	}
	return identity, nil
}

func abLoadContent(ctx context.Context, tx gdb.TX, in ABPrepareInput) (abPayload, error) {
	var payload abPayload
	payload.PostalAddress = strings.TrimSpace(in.PostalAddress)
	sender, err := abCurrentIdentity(in.Sender, payload.PostalAddress)
	if err != nil {
		return payload, err
	}
	payload.Sender = sender
	for n, id := range [2]int64{in.TemplateAID, in.TemplateBID} {
		row, err := tx.Ctx(ctx).GetOne("SELECT subject,content FROM email_templates WHERE id=?", id)
		if err != nil {
			return payload, err
		}
		template := abTemplate{ID: id, Subject: row["subject"].String()}
		expectedSubject := abSubject
		if n == 1 {
			expectedSubject += " (B)"
		}
		source := row["content"].String()
		template.SHA256 = abHash([]byte(source))
		if template.Subject != expectedSubject || template.SHA256 != abTemplateHashes[n] {
			return payload, ErrCampaignTemplate
		}
		template.HTML, err = abCampaignHTML(source, payload.PostalAddress)
		if err != nil {
			return payload, err
		}
		payload.Templates[n] = template
	}
	return payload, nil
}

func PrepareAB(ctx context.Context, db gdb.DB, actor int64, in ABPrepareInput) (out ABRun, err error) {
	if db == nil || actor <= 0 || !in.Confirmed || in.TemplateAID <= 0 || in.TemplateBID <= 0 ||
		in.TemplateAID == in.TemplateBID || len(in.Sender) > 320 ||
		!validCampaignText(in.IdempotencyKey, 12, 80) ||
		!validCampaignText(strings.TrimSpace(in.ConsentReference), 5, 240) {
		return out, ErrABInput
	}
	cohort, err := abCohort()
	if err != nil {
		return out, err
	}
	inputAddresses, err := abEmailList(in.Recipients)
	if err != nil || !sameABCohort(inputAddresses, cohort) {
		return out, ErrABInput
	}
	in.Recipients = cohort
	raw, err := json.Marshal(in)
	if err != nil {
		return out, err
	}
	digest := abHash(raw)
	var runID int64
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	err = db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := suppression.AcquireTx(ctx, tx); err != nil {
			return err
		}
		if err := lockAB(ctx, tx, false); err != nil {
			return err
		}
		existing, err := tx.Ctx(ctx).GetOne("SELECT id,request_hash FROM okwhip_bulk_ab_runs WHERE owner_id=? AND idempotency_key=?", actor, in.IdempotencyKey)
		if err != nil {
			return err
		}
		if !existing.IsEmpty() {
			if existing["request_hash"].String() != digest {
				return ErrABInput
			}
			runID = existing["id"].Int64()
			return nil
		}
		// A one-off run stays a single run even after explicit close.
		previous, err := tx.Ctx(ctx).GetOne("SELECT id FROM okwhip_bulk_ab_runs LIMIT 1")
		if err != nil {
			return err
		}
		if !previous.IsEmpty() {
			return ErrABRun
		}
		// The single approval expires in 24 hours. Do not consume it while
		// HTTPS delivery, suppression or signed unsubscribe is unavailable.
		// Existing receipts remain readable on an idempotent retry above.
		if !campaignAvailable() {
			return ErrCampaignPolicy
		}
		payload, err := abLoadContent(ctx, tx, in)
		if err != nil {
			return err
		}
		if err := abCheckEligible(ctx, tx, cohort); err != nil {
			return err
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		now := abNow()
		run, err := tx.Ctx(ctx).GetOne(`INSERT INTO okwhip_bulk_ab_runs
 (owner_id,idempotency_key,request_hash,consent_reference,created_at,expires_at,a_only,content)
 VALUES (?,?,?,?,?,?,?,CAST(? AS JSONB)) RETURNING id`, actor, in.IdempotencyKey, digest, strings.TrimSpace(in.ConsentReference),
			now.Unix(), now.Add(24*time.Hour).Unix(), in.AOnly, string(raw))
		if err != nil {
			return err
		}
		runID = run["id"].Int64()
		for i, address := range cohort {
			if _, err := tx.Ctx(ctx).Exec("INSERT INTO okwhip_bulk_ab_members(run_id,position,email_norm) VALUES (?,?,?)", runID, i+1, address); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	return GetAB(ctx, db, actor, runID)
}

func abCheckEligible(ctx context.Context, tx gdb.TX, addresses []string) error {
	denied, err := suppression.GuardTx(ctx, tx, addresses)
	if err != nil {
		return err
	}
	if len(denied) != 0 {
		return ErrCampaignChanged
	}
	return verifyManualSources(ctx, tx, addresses)
}
