package bulkmail

import (
	"billionmail-core/internal/service/okwhip/auditarchive"
	"billionmail-core/internal/service/okwhip/customerbatch"
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"errors"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

var ErrTooManyRecipients = errors.New("select fewer companies before previewing mail recipients")

type PreviewInput struct {
	BatchID    int64   `json:"batch_id"`
	CompanyIDs []int64 `json:"company_ids"`
}

type PreviewRow struct {
	Assessment
	CompanyIDs      []int64 `json:"company_ids"`
	DeliveryAddress string  `json:"delivery_address,omitempty"`
	LastSentAt      int64   `json:"last_sent_at,omitempty"`
	HistorySource   string  `json:"history_source,omitempty"`
}

type PreviewResult struct {
	BatchID int64        `json:"batch_id"`
	Rows    []PreviewRow `json:"rows"`
}

type previewCandidate struct {
	companyIDs      []int64
	email           string
	deliveryAddress string
	blockReason     string
	allArchived     bool
}

// Preview checks a bounded, explicit selection against current batch membership,
// suppression, explicit email consent and structured send records.
func Preview(ctx context.Context, db gdb.DB, in PreviewInput) (PreviewResult, error) {
	result := PreviewResult{BatchID: in.BatchID, Rows: []PreviewRow{}}
	if !suppression.Enabled() || db == nil {
		return result, errors.New("email policy unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	selected, err := customerbatch.SelectedCompanies(ctx, db, in.BatchID, in.CompanyIDs)
	if err != nil {
		return result, err
	}
	candidates, emails, err := readPreviewCandidates(ctx, db, selected)
	if err != nil {
		return result, err
	}
	return assessPreviewCandidates(ctx, db, result, candidates, emails)
}

func assessPreviewCandidates(ctx context.Context, db gdb.DB, result PreviewResult, candidates []previewCandidate, emails []string) (PreviewResult, error) {
	history, err := LookupHistory(ctx, db, emails)
	if err != nil {
		return result, err
	}
	blocked := map[string]*suppression.ErrSuppressed{}
	consents := map[string]Consent{}
	if len(emails) > 0 {
		err = db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
			var err error
			blocked, err = suppression.GuardTx(ctx, tx, emails)
			if err == nil {
				consents, err = LookupConsentTx(ctx, tx, emails)
			}
			return err
		})
		if err != nil {
			return result, err
		}
	}
	for _, candidate := range candidates {
		known := history[candidate.email]
		consent := consents[candidate.email]
		blockReason := candidate.blockReason
		if blockReason == "" && candidate.allArchived {
			blockReason = "archived_duplicate"
		}
		if blockReason == "" && consent.State == ConsentStateRevoked {
			blockReason = "email_opt_in_revoked"
		}
		assessment := Assess(Input{
			Email: candidate.email, Blocked: blockReason != "" || blocked[candidate.email] != nil,
			PositiveSend: known.PositiveSend, PendingOrUnknown: known.PendingOrUnknown, HasEmailOptIn: consent.Granted(),
		})
		// A manual list can repeat a confirmed delivery, but a separate
		// unresolved attempt must remain visible and non-selectable.
		if len(candidate.companyIDs) == 0 && assessment.Status == StatusAlreadySent && known.PendingOrUnknown {
			assessment.Status, assessment.Reason = StatusReview, "pending_or_unknown_send"
		}
		if assessment.Status == StatusBlocked && blocked[candidate.email] == nil {
			assessment.Reason = blockReason
		}
		if candidate.email == "" {
			assessment.Reason = "missing_email"
		}
		result.Rows = append(result.Rows, PreviewRow{
			Assessment: assessment, CompanyIDs: candidate.companyIDs, DeliveryAddress: candidate.deliveryAddress,
			LastSentAt: known.LastSentAt, HistorySource: known.Source,
		})
	}
	return result, nil
}

func readPreviewCandidates(ctx context.Context, db gdb.DB, companies []customerbatch.CompanyReference) ([]previewCandidate, []string, error) {
	archive, err := auditarchive.PresentDB(ctx, db)
	if err != nil {
		return nil, nil, err
	}
	return queryPreviewCandidates(archive, companies, func(query string, args ...any) (gdb.Result, error) {
		return db.GetAll(ctx, query, args...)
	})
}

func queryPreviewCandidates(archive bool, companies []customerbatch.CompanyReference, getAll func(string, ...any) (gdb.Result, error)) ([]previewCandidate, []string, error) {
	const maxPreviewRows = 50
	if len(companies) == 0 || len(companies) > maxPreviewRows {
		return nil, nil, customerbatch.ErrInvalid
	}
	args := make([]any, 0, len(companies)+1)
	for _, company := range companies {
		args = append(args, company.ID)
	}
	args = append(args, maxPreviewRows+1)
	parameters := strings.Repeat("?,", len(companies)-1) + "?"
	visible := auditarchive.Clause(archive, auditarchive.Company, "c.id") + ` AND ` +
		auditarchive.Clause(archive, auditarchive.CompanyContact, "sc.id")
	rows, err := getAll(`SELECT c.id,c.status,COALESCE(sc.email,'') AS email,NOT (`+visible+`) AS archived,
 EXISTS(SELECT 1 FROM okwhip_suppressions s WHERE s.kind='domain' AND c.domain<>''
 AND (s.value=c.domain OR right(c.domain,length(s.value)+1)='.'||s.value)) AS company_suppressed,
 COALESCE(contact.active=0,FALSE) AS contact_opted_out
 FROM okwhip_sourcing_companies c LEFT JOIN okwhip_sourcing_contacts sc ON sc.company_id=c.id
 LEFT JOIN okwhip_sourcing_prospects p ON p.company_id=c.id AND p.contact_id=sc.id
 LEFT JOIN bm_contacts contact ON contact.id=p.original_contact_id
 WHERE c.id IN (`+parameters+`) ORDER BY c.id,sc.id LIMIT ?`, args...)
	if err != nil {
		return nil, nil, err
	}
	if len(rows) > maxPreviewRows {
		return nil, nil, ErrTooManyRecipients
	}
	candidates := make([]previewCandidate, 0, len(rows))
	emails := make([]string, 0, len(rows))
	indexByEmail := make(map[string]int, len(rows))
	seenCompanies := make(map[int64]bool, len(companies))
	for _, row := range rows {
		id := row["id"].Int64()
		seenCompanies[id] = true
		email := row["email"].String()
		key, normErr := suppression.Normalize("email", email)
		if normErr != nil {
			candidates = append(candidates, previewCandidate{companyIDs: []int64{id}, email: email})
			continue
		}
		// Canonicalization is for matching. Preserve the local part that
		// appeared in the source and send with its validated ASCII domain.
		email = strings.TrimSpace(email)
		deliveryAddress := email[:strings.LastIndexByte(email, '@')] + key[strings.LastIndexByte(key, '@'):]
		var reason string
		switch {
		case row["company_suppressed"].Bool():
			reason = "suppressed"
		case row["contact_opted_out"].Bool():
			reason = "contact_opted_out"
		case row["status"].String() == "excluded":
			reason = "company_excluded"
		}
		archived := row["archived"].Bool()
		index, exists := indexByEmail[key]
		if !exists {
			indexByEmail[key] = len(candidates)
			emails = append(emails, key)
			candidates = append(candidates, previewCandidate{
				companyIDs: []int64{id}, email: key, deliveryAddress: deliveryAddress, blockReason: reason, allArchived: archived,
			})
			continue
		}
		candidate := &candidates[index]
		if candidate.allArchived && !archived {
			candidate.deliveryAddress = deliveryAddress
		}
		candidate.allArchived = candidate.allArchived && archived
		if candidate.companyIDs[len(candidate.companyIDs)-1] != id {
			candidate.companyIDs = append(candidate.companyIDs, id)
		}
		if candidate.blockReason == "" {
			candidate.blockReason = reason
		}
	}
	if len(seenCompanies) != len(companies) {
		return nil, nil, customerbatch.ErrInvalid
	}
	return candidates, emails, nil
}
