package bulkmail

import (
	"context"
	"errors"
	"strings"
	"time"

	"billionmail-core/internal/service/okwhip/auditarchive"
	"billionmail-core/internal/service/okwhip/suppression"

	"github.com/gogf/gf/v2/database/gdb"
)

const maxManualRecipients = 50
const maxManualAddressBytes = 20 * 1024

var (
	ErrManualAddresses    = errors.New("enter valid recipient email addresses")
	ErrManualAddressLimit = errors.New("too many manually entered recipient email addresses")
)

type ManualReviewInput struct {
	Addresses      string `json:"addresses"`
	IdempotencyKey string `json:"idempotency_key"`
}

func PreviewManual(ctx context.Context, db gdb.DB, addresses string) (PreviewResult, error) {
	candidates, err := parseManualRecipients(addresses)
	if err != nil {
		return PreviewResult{Rows: []PreviewRow{}}, err
	}
	return previewManualRecipients(ctx, db, candidates)
}

func SubmitManualReview(ctx context.Context, db gdb.DB, actorID int64, in ManualReviewInput) (Review, error) {
	candidates, err := parseManualRecipients(in.Addresses)
	if err != nil {
		return Review{}, err
	}
	selection := struct {
		Addresses []string `json:"manual_addresses"`
	}{Addresses: make([]string, 0, len(candidates))}
	for _, candidate := range candidates {
		selection.Addresses = append(selection.Addresses, candidate.deliveryAddress)
	}
	return submitReview(ctx, db, actorID, 0, in.IdempotencyKey, selection, func(ctx context.Context) (PreviewResult, error) {
		return previewManualRecipients(ctx, db, candidates)
	})
}

func parseManualRecipients(addresses string) ([]previewCandidate, error) {
	if len(addresses) > maxManualAddressBytes {
		return nil, ErrManualAddressLimit
	}
	fields := strings.FieldsFunc(addresses, func(r rune) bool {
		return strings.ContainsRune("\r\n,;，；、", r)
	})
	candidates := make([]previewCandidate, 0, min(len(fields), maxManualRecipients))
	seen := make(map[string]bool, cap(candidates))
	count := 0
	for _, field := range fields {
		email := strings.TrimSpace(field)
		if email == "" {
			continue
		}
		count++
		if count > maxManualRecipients {
			return nil, ErrManualAddressLimit
		}
		key, err := suppression.Normalize("email", email)
		if err != nil {
			return nil, ErrManualAddresses
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		candidates = append(candidates, previewCandidate{
			companyIDs:      []int64{},
			email:           key,
			deliveryAddress: email[:strings.LastIndexByte(email, '@')] + key[strings.LastIndexByte(key, '@'):],
		})
	}
	if len(candidates) == 0 {
		return nil, ErrManualAddresses
	}
	return candidates, nil
}

func previewManualRecipients(ctx context.Context, db gdb.DB, candidates []previewCandidate) (PreviewResult, error) {
	result := PreviewResult{Rows: []PreviewRow{}}
	if !suppression.Enabled() || db == nil {
		return result, errors.New("email policy unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	archive, err := auditarchive.PresentDB(ctx, db)
	if err != nil {
		return result, err
	}
	emails := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		emails = append(emails, candidate.email)
	}
	blocks, err := manualSourceBlocks(archive, emails, func(query string, args ...any) (gdb.Result, error) {
		return db.GetAll(ctx, query, args...)
	})
	if err != nil {
		return result, err
	}
	for i := range candidates {
		candidates[i].blockReason = blocks[candidates[i].email].reason()
	}
	return assessPreviewCandidates(ctx, db, result, candidates, emails)
}

type manualSourceBlock struct {
	companySuppressed bool
	contactOptedOut   bool
	companyExcluded   bool
	allArchived       bool
}

func (block manualSourceBlock) reason() string {
	switch {
	case block.companySuppressed:
		return "suppressed"
	case block.contactOptedOut:
		return "contact_opted_out"
	case block.companyExcluded:
		return "company_excluded"
	case block.allArchived:
		return "archived_duplicate"
	default:
		return ""
	}
}

// Manual entry can use independently subscribed addresses. If an address
// belongs to a known sourcing contact, it inherits that contact's restrictions.
func manualSourceBlocks(archive bool, emails []string, getAll func(string, ...any) (gdb.Result, error)) (map[string]manualSourceBlock, error) {
	args, aliases, err := historyLookupArgs(emails)
	if err != nil {
		return nil, err
	}
	blocks := make(map[string]manualSourceBlock, len(emails))
	if len(args) == 0 {
		return blocks, nil
	}
	parameters := strings.Repeat("(CAST(? AS TEXT)),", len(args)-1) + "(CAST(? AS TEXT))"
	visible := auditarchive.Clause(archive, auditarchive.Company, "c.id") + " AND " +
		auditarchive.Clause(archive, auditarchive.CompanyContact, "sc.id")
	rows, err := getAll(`WITH targets(recipient) AS (VALUES `+parameters+`)
 SELECT t.recipient, BOOL_OR(c.status='excluded') AS company_excluded,
 BOOL_OR(COALESCE(contact.active=0,FALSE)) AS contact_opted_out,
 BOOL_OR(EXISTS(SELECT 1 FROM okwhip_suppressions s WHERE s.kind='domain' AND c.domain<>''
 AND (s.value=c.domain OR right(c.domain,length(s.value)+1)='.'||s.value))) AS company_suppressed,
 BOOL_AND(NOT (`+visible+`)) AS all_archived
 FROM targets t
 JOIN okwhip_sourcing_contacts sc ON LOWER(BTRIM(sc.email,E' \t\n\r\f\013'))=t.recipient
 JOIN okwhip_sourcing_companies c ON c.id=sc.company_id
 LEFT JOIN okwhip_sourcing_prospects p ON p.company_id=c.id AND p.contact_id=sc.id
 LEFT JOIN bm_contacts contact ON contact.id=p.original_contact_id
 GROUP BY t.recipient`, args...)
	if err != nil {
		return nil, errors.New("manual recipient sourcing restrictions unavailable")
	}
	for _, row := range rows {
		email, found := aliases[row["recipient"].String()]
		if !found {
			continue
		}
		previous, seen := blocks[email]
		blocks[email] = manualSourceBlock{
			companySuppressed: previous.companySuppressed || row["company_suppressed"].Bool(),
			contactOptedOut:   previous.contactOptedOut || row["contact_opted_out"].Bool(),
			companyExcluded:   previous.companyExcluded || row["company_excluded"].Bool(),
			allArchived:       (!seen || previous.allArchived) && row["all_archived"].Bool(),
		}
	}
	return blocks, nil
}

func verifyManualSources(ctx context.Context, tx gdb.TX, emails []string) error {
	archive, err := auditarchive.PresentTX(tx.Ctx(ctx))
	if err != nil {
		return err
	}
	blocks, err := manualSourceBlocks(archive, emails, tx.Ctx(ctx).GetAll)
	if err != nil {
		return err
	}
	for _, block := range blocks {
		if block.reason() != "" {
			return ErrCampaignChanged
		}
	}
	return nil
}
