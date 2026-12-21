package outreach

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"

	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"github.com/gogf/gf/v2/database/gdb"
)

// A draft never carries a fingerprint, authorization, mailbox or receipt state.
// The selected subset and independent edits can both be incomplete.
type AmandaBatchText struct {
	Design     *outreachsmtp.Design `json:"design,omitempty"`
	Recipients []string             `json:"recipients"`
	Subject    string               `json:"subject"`
	Body       string               `json:"body"`
	Individual bool                 `json:"individual"`
	Copies     []AmandaPersonalized `json:"copies"`
}

type AmandaBatchDraftInput struct {
	Action    string           `json:"action"`
	ReviewIDs []int64          `json:"review_ids,omitempty"`
	Version   *int64           `json:"version,omitempty"`
	Draft     *AmandaBatchText `json:"draft,omitempty"`
	Recipient string           `json:"recipient,omitempty"`
}

type batchSummary struct {
	ReviewIDs []int64 `json:"review_ids"`
	UpdatedAt int64   `json:"updated_at"`
}

type AmandaBatchDraftData struct {
	Pending    []string             `json:"pending,omitempty"`
	LastSentAt []int64              `json:"last_sent_at,omitempty"`
	Profiles   []AmandaGroupProfile `json:"profiles,omitempty"`
	batchSummary
	Version   int64            `json:"version"`
	Eligible  []string         `json:"eligible,omitempty"`
	Draft     *AmandaBatchText `json:"draft,omitempty"`
	Attempted []string         `json:"attempted,omitempty"`
	Recent    []batchSummary   `json:"recent,omitempty"`
}

// The server alone appends attempts. If an acknowledgement is lost between
// devices, absence from the receipt table cannot be interpreted as "unsent".
type batchContent struct {
	PriorReceipt map[string]string `json:"prior_receipt,omitempty"`
	Draft        AmandaBatchText   `json:"draft"`
	Attempted    []string          `json:"attempted"`
}

func batchAAD(actor int64, ids string, version, stamp int64) []byte {
	return []byte(fmt.Sprintf("okwhip:amanda:batch:v1:%d:%s:%d:%d", actor, ids, version, stamp))
}

func batchLookup(ids []int64) (AmandaLookup, bool) {
	if len(ids) == 0 {
		return AmandaLookup{}, false
	}
	lookup := AmandaLookup{ReviewID: ids[0], ReviewIDs: ids}
	return lookup, lookup.valid()
}

func (in AmandaBatchDraftInput) valid() bool {
	read := in.Version == nil && in.Draft == nil && in.Recipient == ""
	if in.Action == "list" {
		return read && in.ReviewIDs == nil
	}
	if _, ok := batchLookup(in.ReviewIDs); !ok {
		return false
	}
	if in.Action == "get" {
		return read
	}
	if in.Version == nil || *in.Version < 0 || *in.Version == math.MaxInt64 {
		return false
	}
	switch in.Action {
	case "save":
		return in.Draft != nil && in.Recipient == ""
	case "mark":
		return *in.Version > 0 && in.Draft == nil && in.Recipient != ""
	}
	return false
}

func (b batchContent) valid(eligible []string) bool {
	allowed := make(map[string]bool, len(eligible))
	for _, address := range eligible {
		allowed[address] = address != ""
	}
	unique := func(addresses []string) bool {
		seen := map[string]bool{}
		for _, address := range addresses {
			if !allowed[address] || seen[address] {
				return false
			}
			seen[address] = true
		}
		return true
	}
	validText := func(subject, body string) bool {
		return (AmandaComposeDraftData{Channel: "amanda", BodyMode: "plain", Subject: subject, Body: body}).valid()
	}
	d := b.Draft
	if !d.Design.Valid() || d.Recipients == nil || d.Copies == nil || !unique(d.Recipients) || !unique(b.Attempted) ||
		!validText(d.Subject, d.Body) || len(d.Copies) > len(eligible) || (!d.Individual && len(d.Copies) > 0) {
		return false
	}
	addresses := make([]string, len(d.Copies))
	for i, copy := range d.Copies {
		if !validText(copy.Subject, copy.Body) {
			return false
		}
		addresses[i] = copy.Recipient
	}
	raw, err := json.Marshal(d.Copies)
	return err == nil && len(raw) <= maxPersonalizedBytes && unique(addresses)
}

// Never clear a new, possibly interrupted submission just because the
// address has an older accepted receipt. Receipts arrive ordered by ledger ID.
func (b *batchContent) reconcile(receipts []AmandaReceipt) (map[string]bool, map[string]string) {
	blocked := make(map[string]bool)
	latest := make(map[string]string)
	for _, r := range receipts {
		if !r.accepted() {
			blocked[r.Recipient] = true
			continue
		}
		latest[r.Recipient] = r.Reference
	}
	b.Attempted = slices.DeleteFunc(b.Attempted, func(address string) bool {
		if !blocked[address] && latest[address] != "" && latest[address] != b.PriorReceipt[address] {
			delete(b.PriorReceipt, address)
			return true
		}
		blocked[address] = true
		return false
	})
	return blocked, latest
}

func (b *batchContent) change(in AmandaBatchDraftInput, eligible []string, receipts []AmandaReceipt) error {
	blocked, latest := b.reconcile(receipts)
	if in.Action == "mark" {
		if blocked[in.Recipient] || !slices.Contains(b.Draft.Recipients, in.Recipient) {
			return ErrSelection
		}
		b.Attempted = append(b.Attempted, in.Recipient)
		if ref := latest[in.Recipient]; ref != "" {
			if b.PriorReceipt == nil {
				b.PriorReceipt = make(map[string]string)
			}
			b.PriorReceipt[in.Recipient] = ref
		}
	} else {
		for _, address := range in.Draft.Recipients {
			if blocked[address] {
				return ErrSelection
			}
		}
		b.Draft = *in.Draft
	}
	if !b.valid(eligible) {
		return ErrComposeDraftInput
	}
	return nil
}

func AmandaBatchDraft(ctx context.Context, db gdb.DB, actor int64, in AmandaBatchDraftInput) (AmandaBatchDraftData, error) {
	var out AmandaBatchDraftData
	if !in.valid() {
		return out, ErrComposeDraftInput
	}
	lookup, _ := batchLookup(in.ReviewIDs)
	err := liveAmanda().transaction(ctx, db, actor, lookup, func(ctx context.Context, tx gdb.TX, a amandaSnapshot) error {
		if !a.status.CanSetLimit {
			return ErrPaused
		}
		if in.Action == "list" {
			rows, err := tx.Ctx(ctx).GetAll("SELECT review_ids,updated_at FROM okwhip_amanda_batch_drafts WHERE actor=? ORDER BY updated_at DESC,review_ids LIMIT 20", actor)
			if err != nil {
				return err
			}
			for _, row := range rows {
				summary := batchSummary{UpdatedAt: row["updated_at"].Int64()}
				if json.Unmarshal(row["review_ids"].Bytes(), &summary.ReviewIDs) != nil {
					return ErrUnavailable
				}
				if _, ok := batchLookup(summary.ReviewIDs); !ok {
					return ErrUnavailable
				}
				out.Recent = append(out.Recent, summary)
			}
			return nil
		}
		// transaction has verified every immutable review belongs to this
		// owner. Match the exact delivery spelling, never an alternate alias.
		var eligible, keys []string
		for _, row := range a.review.Snapshot.Rows {
			if bulkmail.AmandaReviewRecipient(row) && row.DeliveryAddress != "" {
				eligible = append(eligible, row.DeliveryAddress)
				keys = append(keys, row.Email)
			}
		}
		if len(eligible) == 0 {
			return ErrSelection
		}
		out.ReviewIDs = in.ReviewIDs
		key, _ := json.Marshal(in.ReviewIDs)
		ids := string(key)
		row, err := tx.Ctx(ctx).GetOne("SELECT version,updated_at,content FROM okwhip_amanda_batch_drafts WHERE actor=? AND review_ids=? FOR UPDATE", actor, ids)
		if err != nil {
			return err
		}
		var content batchContent
		if !row.IsEmpty() {
			out.Version, out.UpdatedAt = row["version"].Int64(), row["updated_at"].Int64()
			if openAmandaDraft(row["content"].String(), batchAAD(actor, ids, out.Version, out.UpdatedAt), &content) != nil || !content.valid(eligible) {
				return ErrUnavailable
			}
		}
		if in.Action == "get" {
			out.Eligible = eligible
			history, err := bulkmail.DraftHistoryTx(ctx, tx, keys)
			if err != nil {
				return err
			}
			for i, item := range history {
				out.LastSentAt = append(out.LastSentAt, item.LastSentAt)
				if item.PendingOrUnknown {
					out.Pending = append(out.Pending, eligible[i])
				}
			}
			out.Profiles, err = loadGroupProfiles(tx.Ctx(ctx), actor, eligible)
			if err != nil {
				return err
			}
			if out.Version > 0 {
				content.reconcile(a.status.Receipts)
				out.Draft, out.Attempted = &content.Draft, content.Attempted
			}
			return nil
		}
		if *in.Version != out.Version {
			return ErrComposeDraftChanged
		}
		if err := content.change(in, eligible, a.status.Receipts); err != nil {
			return err
		}
		out.Version++
		out.UpdatedAt = a.now.Unix()
		sealed, err := sealAmandaDraft(content, batchAAD(actor, ids, out.Version, out.UpdatedAt))
		if err != nil {
			return err
		}
		row, err = tx.Ctx(ctx).GetOne(`INSERT INTO okwhip_amanda_batch_drafts(actor,review_ids,version,updated_at,content)
 VALUES(?,?,?,?,?) ON CONFLICT(actor,review_ids) DO UPDATE SET version=EXCLUDED.version,updated_at=EXCLUDED.updated_at,content=EXCLUDED.content
 WHERE okwhip_amanda_batch_drafts.version=? RETURNING version`, actor, ids, out.Version, out.UpdatedAt, sealed, *in.Version)
		if err != nil {
			return err
		}
		if row.IsEmpty() {
			return ErrComposeDraftChanged
		}
		return nil
	})
	if err != nil {
		return AmandaBatchDraftData{}, safe(err)
	}
	return out, nil
}
