package bulkmail

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"billionmail-core/internal/service/okwhip/suppression"

	"github.com/gogf/gf/v2/database/gdb"
)

const (
	ConsentStateNone    = "none"
	ConsentStateGranted = "granted"
	ConsentStateRevoked = "revoked"
)

var (
	ErrConsentInvalid     = errors.New("valid explicit email marketing consent evidence is required")
	ErrConsentConflict    = errors.New("consent evidence is stale or conflicts with a recorded event")
	ErrConsentSuppressed  = errors.New("address has an active email suppression")
	ErrConsentUnavailable = errors.New("email marketing consent storage is unavailable")
)

type ConsentInput struct {
	Email      string `json:"email"`
	Source     string `json:"source"`
	Reference  string `json:"reference"`
	OccurredAt int64  `json:"occurred_at"`
	Explicit   bool   `json:"explicit"`
}

type ConsentRevokeInput struct {
	Email      string `json:"email"`
	Reference  string `json:"reference"`
	OccurredAt int64  `json:"occurred_at"`
}

type Consent struct {
	Email      string `json:"email"`
	State      string `json:"state"`
	Source     string `json:"source,omitempty"`
	Reference  string `json:"reference,omitempty"`
	OccurredAt int64  `json:"occurred_at,omitempty"`
	RecordedAt int64  `json:"recorded_at,omitempty"`
	RecordedBy int64  `json:"recorded_by,omitempty"`
}

func (c Consent) Granted() bool { return c.State == ConsentStateGranted }

const consentColumns = "email,state,source,reference,occurred_at,recorded_at,recorded_by"

func ConsentSchemaStatements() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS okwhip_bulk_mail_consent_events (
 email TEXT NOT NULL CHECK (length(email)>0 AND length(email)<=320),
 state TEXT NOT NULL, source TEXT NOT NULL, reference TEXT NOT NULL CHECK (octet_length(reference) BETWEEN 1 AND 320),
 occurred_at BIGINT NOT NULL CHECK (occurred_at>0),
 recorded_at BIGINT NOT NULL CHECK (recorded_at>=occurred_at),
 recorded_by BIGINT NOT NULL,
 PRIMARY KEY (email,occurred_at,state),
 CHECK ((state='granted' AND recorded_by>0 AND source IN ('confirmed_form','recipient_reply','signed_agreement')) OR
        (state='revoked' AND recorded_by>0 AND source='recipient_withdrawal') OR
        (state='revoked' AND recorded_by=0 AND source='system_unsubscribe')))`,
		// U2 records a public unsubscribe even if a suppression already
		// existed. Preserve the event on removal of that specific entry.
		`CREATE OR REPLACE FUNCTION okwhip_bulk_mail_preserve_unsubscribe()
 RETURNS trigger LANGUAGE plpgsql AS $consent$
 DECLARE
  withdrawn_at BIGINT;
 BEGIN
  IF OLD.kind <> 'email' THEN RETURN OLD; END IF;
  IF to_regclass('okwhip_unsubscribe_audit') IS NOT NULL THEN
   SELECT created_at INTO withdrawn_at FROM okwhip_unsubscribe_audit
   WHERE suppression_id=OLD.id AND actor='public' AND source IN ('u2_token','u2_manual','u2_legacy');
  END IF;
  IF withdrawn_at IS NULL AND OLD.created_by='public' AND OLD.reason='unsubscribe'
   AND OLD.source IN ('u2_token','u2_manual','u2_legacy') THEN
   withdrawn_at := OLD.created_at;
  END IF;
  IF withdrawn_at>0 AND EXISTS (
   SELECT 1 FROM okwhip_bulk_mail_consent_events
   WHERE email=OLD.value AND state='granted' AND occurred_at<=withdrawn_at
  ) THEN
   INSERT INTO okwhip_bulk_mail_consent_events (email,state,source,reference,occurred_at,recorded_at,recorded_by)
   VALUES (OLD.value,'revoked','system_unsubscribe','suppression:'||OLD.id,withdrawn_at,
    greatest(withdrawn_at,floor(extract(epoch from clock_timestamp()))::bigint),0)
   ON CONFLICT (email,occurred_at,state) DO NOTHING;
  END IF;
  RETURN OLD;
 END;
 $consent$`,
		`CREATE OR REPLACE TRIGGER okwhip_bulk_mail_preserve_unsubscribe
 BEFORE DELETE ON okwhip_suppressions FOR EACH ROW EXECUTE FUNCTION okwhip_bulk_mail_preserve_unsubscribe()`,
	}
}

// RecordConsent records staff-reviewed evidence of the recipient's own explicit
// permission to receive marketing email. Callers must authorize staff first.
func RecordConsent(ctx context.Context, db gdb.DB, actorID int64, in ConsentInput) (Consent, error) {
	if !in.Explicit || !validConsentSource(in.Source) {
		return Consent{}, ErrConsentInvalid
	}
	return applyConsent(ctx, db, Consent{
		Email: in.Email, State: ConsentStateGranted, Source: in.Source, Reference: in.Reference,
		OccurredAt: in.OccurredAt, RecordedBy: actorID,
	})
}

func RevokeConsent(ctx context.Context, db gdb.DB, actorID int64, in ConsentRevokeInput) (Consent, error) {
	return applyConsent(ctx, db, Consent{
		Email: in.Email, State: ConsentStateRevoked, Source: "recipient_withdrawal", Reference: in.Reference,
		OccurredAt: in.OccurredAt, RecordedBy: actorID,
	})
}

func validConsentSource(source string) bool {
	switch source {
	case "confirmed_form", "recipient_reply", "signed_agreement":
		return true
	default:
		return false
	}
}

func applyConsent(ctx context.Context, db gdb.DB, event Consent) (Consent, error) {
	email, err := suppression.Normalize("email", event.Email)
	event.Reference = strings.TrimSpace(event.Reference)
	event.RecordedAt = time.Now().Unix()
	if err != nil || event.RecordedBy <= 0 || event.OccurredAt <= 0 || event.OccurredAt > event.RecordedAt ||
		len(event.Reference) == 0 || len(event.Reference) > 320 || !utf8.ValidString(event.Reference) ||
		strings.ContainsFunc(event.Reference, unicode.IsControl) {
		return Consent{}, ErrConsentInvalid
	}
	if db == nil || !suppression.Enabled() {
		return Consent{}, ErrConsentUnavailable
	}
	event.Email = email
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var result Consent
	err = db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		// Use the same exclusive policy gate as a public opt-out. Enqueue and
		// send-time readers using the shared gate see a consistent decision.
		if err := suppression.AcquirePublicOptOutTx(ctx, tx); err != nil {
			return err
		}
		if event.State == ConsentStateGranted {
			err := suppression.CheckTx(ctx, tx, event.Email)
			var blocked *suppression.ErrSuppressed
			if errors.As(err, &blocked) {
				if blocked.Entry.Kind == "email" {
					return ErrConsentSuppressed
				}
			} else if err != nil {
				return err
			}
		}
		latest, err := currentConsent(ctx, tx, event.Email)
		if err != nil {
			return err
		}
		replay, err := tx.Ctx(ctx).GetOne(`SELECT source,reference FROM okwhip_bulk_mail_consent_events
 WHERE email=? AND occurred_at=? AND state=?`, event.Email, event.OccurredAt, event.State)
		if err != nil {
			return err
		}
		if !replay.IsEmpty() {
			if replay["source"].String() != event.Source || replay["reference"].String() != event.Reference {
				return ErrConsentConflict
			}
			result = latest
			return nil
		}
		// A withdrawal supersedes a grant with the same second. A later
		// recipient grant needs a genuinely newer event and new evidence.
		if event.OccurredAt < latest.OccurredAt ||
			(event.OccurredAt == latest.OccurredAt && event.State != ConsentStateRevoked) {
			return ErrConsentConflict
		}
		_, err = tx.Ctx(ctx).Exec(`INSERT INTO okwhip_bulk_mail_consent_events (`+consentColumns+`)
 VALUES (?,?,?,?,?,?,?)`, event.Email, event.State, event.Source, event.Reference, event.OccurredAt, event.RecordedAt, event.RecordedBy)
		if err == nil {
			result = event
		}
		return err
	})
	if err != nil {
		if !errors.Is(err, ErrConsentConflict) && !errors.Is(err, ErrConsentSuppressed) {
			return Consent{}, ErrConsentUnavailable
		}
		return Consent{}, err
	}
	return result, nil
}

func GetConsent(ctx context.Context, db gdb.DB, email string) (Consent, error) {
	key, err := suppression.Normalize("email", email)
	if err != nil {
		return Consent{}, ErrConsentInvalid
	}
	current, err := LookupConsent(ctx, db, []string{key})
	if err != nil {
		return Consent{}, err
	}
	if consent, found := current[key]; found {
		return consent, nil
	}
	return Consent{Email: key, State: ConsentStateNone}, nil
}

func LookupConsent(ctx context.Context, db gdb.DB, emails []string) (map[string]Consent, error) {
	if db == nil || !suppression.Enabled() {
		return nil, ErrConsentUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var result map[string]Consent
	err := db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		var err error
		result, err = LookupConsentTx(ctx, tx, emails)
		return err
	})
	if err != nil && !errors.Is(err, ErrConsentInvalid) {
		return nil, ErrConsentUnavailable
	}
	return result, err
}

// LookupConsentTx returns the latest audited decision for each canonical email.
// This acquires the shared policy lock before reading. Hold the transaction
// until the safety decision is committed. An absent entry grants no permission.
func LookupConsentTx(ctx context.Context, tx gdb.TX, emails []string) (map[string]Consent, error) {
	result := make(map[string]Consent, len(emails))
	if len(emails) > maxHistoryEmails {
		return nil, ErrConsentInvalid
	}
	if tx == nil || !suppression.Enabled() {
		return nil, ErrConsentUnavailable
	}
	if len(emails) == 0 {
		return result, nil
	}
	args := make([]any, 0, len(emails))
	for _, email := range emails {
		key, err := suppression.Normalize("email", email)
		if err != nil {
			return nil, ErrConsentInvalid
		}
		args = append(args, key)
	}
	if err := suppression.AcquireTx(ctx, tx); err != nil {
		return nil, ErrConsentUnavailable
	}
	params := strings.Repeat("?,", len(args)-1) + "?"
	rows, err := tx.Ctx(ctx).GetAll(`SELECT DISTINCT ON (email) `+consentColumns+` FROM okwhip_bulk_mail_consent_events
 WHERE email IN (`+params+`) ORDER BY email,occurred_at DESC,(state='revoked') DESC`, args...)
	if err != nil {
		return nil, ErrConsentUnavailable
	}
	for _, row := range rows {
		consent := consentFromRow(row)
		result[consent.Email] = consent
	}
	return result, nil
}

func currentConsent(ctx context.Context, tx gdb.TX, email string) (Consent, error) {
	row, err := tx.Ctx(ctx).GetOne(`SELECT `+consentColumns+` FROM okwhip_bulk_mail_consent_events
 WHERE email=? ORDER BY occurred_at DESC,(state='revoked') DESC LIMIT 1`, email)
	return consentFromRow(row), err
}

func consentFromRow(row gdb.Record) Consent {
	return Consent{
		Email: row["email"].String(), State: row["state"].String(), Source: row["source"].String(),
		Reference: row["reference"].String(), OccurredAt: row["occurred_at"].Int64(),
		RecordedAt: row["recorded_at"].Int64(), RecordedBy: row["recorded_by"].Int64(),
	}
}
