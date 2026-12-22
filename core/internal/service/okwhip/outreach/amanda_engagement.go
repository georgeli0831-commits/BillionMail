package outreach

import (
	"context"
	"encoding/json"
	"time"

	"billionmail-core/internal/service/okwhip/abtracking"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"github.com/gogf/gf/v2/database/gdb"
)

func amandaTrackingSlots(design *outreachsmtp.Design) []int {
	slots := make([]int, 0, len(design.Blocks))
	for i, b := range design.Blocks {
		if abtracking.AllowedAmandaTarget(b.Href) {
			slots = append(slots, i)
		}
	}
	return slots
}

// Issue only after final approval, inside the same transaction as the
// reservation. An incomplete set rolls back before SMTP is called.
func trackAmanda(ctx context.Context, tx gdb.TX, msg *outreachsmtp.Message, now time.Time) error {
	if msg.Design == nil {
		return ErrRequest
	}
	open, err := abtracking.IssueAmanda(ctx, tx, msg.Reference, -1, "", "", now)
	if err != nil {
		return ErrUnavailable
	}
	t := &outreachsmtp.AmandaTracking{Open: open, Clicks: make(map[int]string)}
	for _, i := range amandaTrackingSlots(msg.Design) {
		b := msg.Design.Blocks[i]
		token, err := abtracking.IssueAmanda(ctx, tx, msg.Reference, i, b.Text, b.Href, now)
		if err != nil {
			return ErrUnavailable
		}
		t.Clicks[i] = token
	}
	msg.Tracking = t
	return nil
}

type AmandaEngagementData struct {
	Enabled   bool                  `json:"enabled"`
	Rows      []AmandaEngagementRow `json:"rows"`
	Truncated bool                  `json:"truncated"`
}
type AmandaEngagementRow struct {
	DeliverySignals
	Replies    int64              `json:"replies"`
	Channel    string             `json:"channel"`
	CampaignID string             `json:"campaign_id,omitempty"`
	Variant    string             `json:"variant,omitempty"`
	Reference  string             `json:"reference"`
	Recipient  string             `json:"recipient"`
	Company    string             `json:"company"`
	Subject    string             `json:"subject"`
	SentAt     int64              `json:"sent_at"`
	ReviewID   int64              `json:"review_id"`
	Tracked    bool               `json:"tracked"`
	Opens      int64              `json:"opens"`
	LastOpen   int64              `json:"last_open"`
	Automated  int64              `json:"automated"`
	Replied    bool               `json:"replied"`
	Suppressed bool               `json:"suppressed"`
	Links      []AmandaLinkSignal `json:"links"`
}
type AmandaLinkSignal struct {
	Label     string `json:"label"`
	URL       string `json:"url"`
	Clicks    int64  `json:"clicks"`
	LastClick int64  `json:"last_click"`
}

// Count only accepted original deliveries. Never infer an open from a click,
// a missing pixel from an old send, or consent to contact from any event.
func AmandaEngagement(ctx context.Context, db gdb.DB, actor int64, _ AmandaSendIndexInput) (AmandaEngagementData, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var empty AmandaEngagementData
	st, err := AmandaStatusFor(ctx, db, actor, AmandaLookup{})
	if err != nil {
		return empty, safe(err)
	}
	if !st.CanSetLimit {
		return empty, ErrPaused
	}

	const limit = 1000
	rows, err := db.GetAll(ctx, `WITH `+companyLinks+`, recent AS (
 SELECT * FROM okwhip_outreach_deliveries WHERE actor=? AND mailbox=? AND state='accepted'
 AND evidence->>'amanda_review_id' IS NOT NULL AND evidence->>'confirmed'='true'
 ORDER BY sent_at DESC,id DESC LIMIT ?)
 SELECT COALESCE(root.evidence->>'channel','amanda') channel,root.evidence->>'campaign_id' campaign_id,root.evidence->>'variant' variant,
 root.reference,root.sent_at,root.evidence->>'amanda_review_id' review_id,
 COALESCE(root.evidence->>'delivery_address',root.email) recipient,org.company_name,
 m.actor,m.thread_ref,m.delivery_ref,m.direction,m.event_key,m.stamp,m.content,
 delivery.reason, delivery.bounced_at, response.replies, response.replied_at,
 (EXISTS(SELECT 1 FROM okwhip_outreach_deliveries dx JOIN okwhip_mail_feedback fb
 ON fb.line='outreach' AND fb.reference=dx.reference
 WHERE dx.actor=root.actor AND dx.mailbox=root.mailbox AND dx.email=root.email AND fb.kind IN ('hard_bounce','complaint','unsubscribe'))
 OR EXISTS(SELECT 1 FROM okwhip_suppressions s
 WHERE (s.kind='email' AND s.value=root.email) OR (s.kind='domain' AND
 (s.value=root.company_domain OR right(root.company_domain,length(s.value)+1)='.'||s.value)))) suppressed,
 COALESCE((SELECT json_agg(json_build_object('slot',t.slot,'label',t.label,'url',t.target,
 'clicks',t.hits,'last_click',t.last_seen_at,'automated',t.automated) ORDER BY t.slot)
 FROM okwhip_amanda_tracking t WHERE t.reference=root.reference),'[]'::json) events
 FROM recent root LEFT JOIN links org ON org.email=root.email
 LEFT JOIN okwhip_amanda_messages m ON m.actor=root.actor AND m.thread_ref=root.reference
 AND m.delivery_ref=root.reference AND m.direction='out' AND m.event_key='out:'||root.reference
 `+deliveryJoins+` ORDER BY root.sent_at DESC,root.id DESC`, actor, st.Sender, limit+1)
	if err != nil {
		return empty, ErrUnavailable
	}
	out := AmandaEngagementData{Enabled: st.TrackingAvailable, Rows: make([]AmandaEngagementRow, 0, len(rows)), Truncated: len(rows) > limit}
	for _, r := range rows[:min(len(rows), limit)] {
		item := AmandaEngagementRow{Channel: r["channel"].String(), CampaignID: r["campaign_id"].String(), Variant: r["variant"].String(),
			Reference: r["reference"].String(), Recipient: r["recipient"].String(), Company: r["company_name"].String(), SentAt: r["sent_at"].Int64(), ReviewID: r["review_id"].Int64(), DeliverySignals: readSignals(r), Replies: r["replies"].Int64(), Replied: r["replies"].Int64() > 0, Suppressed: r["suppressed"].Bool(), Links: []AmandaLinkSignal{}}
		if r["content"].String() != "" {
			if letter, err := readLetter(r); err == nil {
				item.Subject = letter.Subject
			}
		}
		var events []struct {
			AmandaLinkSignal
			Slot      int   `json:"slot"`
			Automated int64 `json:"automated"`
		}
		if json.Unmarshal(r["events"].Bytes(), &events) != nil {
			return empty, ErrUnavailable
		}
		for _, ev := range events {
			item.Automated += ev.Automated
			if ev.Slot == -1 {
				item.Tracked = true
				item.Opens = ev.Clicks
				item.LastOpen = ev.LastClick
			} else {
				item.Links = append(item.Links, ev.AmandaLinkSignal)
			}
		}
		out.Rows = append(out.Rows, item)
	}
	return out, nil
}
