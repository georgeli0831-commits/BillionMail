package outreach

import "github.com/gogf/gf/v2/database/gdb"

// Read-only observations are independent of the submission receipt. An
// accepted message can bounce later. Do not relabel a repeat by email address.
type DeliverySignals struct {
	BounceReason string `json:"bounce_reason,omitempty"`
	BouncedAt    int64  `json:"bounced_at,omitempty"`
	RepliedAt    int64  `json:"replied_at,omitempty"`
}

func readSignals(r gdb.Record) DeliverySignals {
	return DeliverySignals{BounceReason: r["reason"].String(), BouncedAt: r["bounced_at"].Int64(), RepliedAt: r["replied_at"].Int64()}
}

const deliveryJoins = `
 LEFT JOIN LATERAL (
 SELECT COALESCE(NULLIF(f.reason,''),f.kind) reason, f.stamp bounced_at
 FROM okwhip_mail_feedback f WHERE f.line='outreach' AND f.reference=root.reference
 AND f.kind IN ('hard_bounce','soft_bounce','policy_rejection')
 ORDER BY f.stamp DESC,f.id DESC LIMIT 1) delivery ON true
 LEFT JOIN LATERAL (
 SELECT count(*) replies,max(i.stamp) replied_at FROM okwhip_amanda_messages i
 WHERE i.actor=root.actor AND i.thread_ref=root.reference AND i.direction='in') response ON true
`

// A reply or follow-up can also bounce. Scope the thread badge to this
// conversation, retaining recipient-wide complaints and unsubscribe notices.
const threadFeedback = `
 LEFT JOIN LATERAL (
 SELECT f.kind,f.stamp,CASE WHEN f.kind IN ('hard_bounce','soft_bounce','policy_rejection')
 THEN COALESCE(NULLIF(f.reason,''),f.kind) END reason
 FROM okwhip_mail_feedback f JOIN okwhip_outreach_deliveries src ON src.reference=f.reference
 WHERE f.line='outreach' AND src.actor=root.actor AND src.mailbox=root.mailbox AND src.email=root.email
 AND (f.kind IN ('complaint','unsubscribe') OR
 (f.kind IN ('hard_bounce','soft_bounce','policy_rejection') AND EXISTS (
 SELECT 1 FROM okwhip_amanda_messages sent WHERE sent.actor=root.actor AND sent.thread_ref=root.reference
 AND sent.direction='out' AND sent.delivery_ref=src.reference)))
 ORDER BY f.stamp DESC,f.id DESC LIMIT 1) thread_result ON true `
