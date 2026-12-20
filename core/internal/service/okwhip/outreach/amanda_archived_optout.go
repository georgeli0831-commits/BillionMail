package outreach

import (
	"context"

	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"github.com/gogf/gf/v2/database/gdb"
)

// Only retrieve encrypted inbound rows still bound to the same accepted
// owner, original thread, delivery and canonical address.
const storedAmandaInbound = `SELECT m.*,d.email FROM okwhip_amanda_messages m
 JOIN okwhip_outreach_deliveries d ON d.actor=m.actor AND d.reference=m.delivery_ref AND d.state='accepted'
 JOIN okwhip_outreach_deliveries root ON root.actor=m.actor AND root.reference=m.thread_ref
 AND root.email=d.email AND root.mailbox=d.mailbox AND root.state='accepted'
 WHERE m.actor=? AND d.mailbox=? AND m.direction='in'
 AND COALESCE(d.evidence->>'thread_ref',d.reference)=m.thread_ref`

func (a amandaSnapshot) reviewStoredOptOut(ctx context.Context, tx gdb.TX, row gdb.Record) error {
	l, err := readLetter(row)
	email := row["email"].String()
	if err != nil || !outreachsmtp.ValidAmandaMessageID(l.MessageID) || !outreachsmtp.ValidAmandaRecipient(email) ||
		!threadRef.MatchString(row["thread_ref"].String()) || !threadRef.MatchString(row["delivery_ref"].String()) ||
		inboundEvent(email, l.MessageID) != row["event_key"].String() {
		// An unreadable historical message must not poison the next batch
		// or cause a suppression based on unverified data.
		_, err = tx.Ctx(ctx).Exec("UPDATE okwhip_amanda_inbox SET unmatched_count=unmatched_count+1 WHERE actor=?", a.actor)
		return err
	}
	if !explicitOptOut(l) {
		return nil
	}
	return a.inboxFeedback(ctx, tx, row["delivery_ref"].String(), email, "unsubscribe")
}

// One descending pass also covers replies no longer retained by the provider.
// New arrivals have larger IDs and are handled directly by linkReply. Zero is
// terminal, including after a UIDVALIDITY change or a process restart.
func (a amandaSnapshot) reviewArchivedInbox(ctx context.Context, tx gdb.TX, before int64) error {
	if before == 0 {
		return nil
	}
	const batchSize = 50
	rows, err := tx.Ctx(ctx).GetAll(storedAmandaInbound+" AND m.id<? ORDER BY m.id DESC LIMIT ?", a.actor, a.status.Sender, before, batchSize)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err := a.reviewStoredOptOut(ctx, tx, row); err != nil {
			return err
		}
	}
	var next int64
	if len(rows) == batchSize {
		next = rows[len(rows)-1]["id"].Int64()
	}
	_, err = tx.Ctx(ctx).Exec("UPDATE okwhip_amanda_inbox SET optout_before=? WHERE actor=?", next, a.actor)
	return err
}
