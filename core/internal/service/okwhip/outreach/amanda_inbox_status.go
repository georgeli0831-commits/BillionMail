package outreach

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"

	"github.com/gogf/gf/v2/database/gdb"
)

type AmandaInboxInput struct {
	Action    string `json:"action"`
	ThreadID  string `json:"thread_id"`
	ThroughID string `json:"through_id"`
}

type AmandaInboxStatus struct {
	CatchingUp     bool   `json:"catching_up"`
	UnmatchedCount int64  `json:"unmatched_count"`
	Unread         int    `json:"unread"`
	Revision       string `json:"revision"`
	LastSync       int64  `json:"last_sync"`
	SyncError      bool   `json:"sync_error"`
	AutoSync       bool   `json:"auto_sync"`
	AIEnabled      bool   `json:"ai_enabled"`
}

func (in AmandaInboxInput) cursor() (int64, bool) {
	if in.Action == "status" {
		return 0, in.ThreadID == "" && in.ThroughID == ""
	}
	if in.Action != "read" || !threadRef.MatchString(in.ThreadID) {
		return 0, false
	}
	id, err := strconv.ParseInt(in.ThroughID, 10, 64)
	return id, err == nil && id > 0 && strconv.FormatInt(id, 10) == in.ThroughID
}

// The badge, read marker and visible conversations share the same owner and
// envelope boundaries. The sender's Date header is never a read cursor.
const amandaInboxScope = `
 FROM okwhip_amanda_messages m
 JOIN okwhip_outreach_deliveries root ON root.reference=m.thread_ref AND root.actor=m.actor
 JOIN okwhip_outreach_deliveries d ON d.reference=m.delivery_ref AND d.actor=m.actor AND d.email=root.email AND d.mailbox=root.mailbox
 LEFT JOIN okwhip_amanda_reads mark ON mark.actor=m.actor AND mark.thread_ref=m.thread_ref
 WHERE m.actor=? AND root.mailbox=? AND root.state='accepted' AND (m.direction='out' OR d.state='accepted')`

const amandaUnreadCount = `count(*) FILTER (WHERE m.direction='in' AND m.id>coalesce(mark.through_id,0))`

func AmandaInbox(ctx context.Context, db gdb.DB, actor int64, in AmandaInboxInput) (AmandaInboxStatus, error) {
	through, valid := in.cursor()
	if !valid {
		return AmandaInboxStatus{}, ErrSelection
	}
	var out AmandaInboxStatus
	err := liveAmanda().transaction(ctx, db, actor, AmandaLookup{}, func(ctx context.Context, tx gdb.TX, a amandaSnapshot) error {
		if !a.status.CanSetLimit {
			return ErrPaused
		}
		if through > 0 {
			r, err := tx.Ctx(ctx).GetOne("SELECT 1"+amandaInboxScope+
				" AND m.direction='in' AND m.id=? AND m.thread_ref=?", actor, a.status.Sender, through, in.ThreadID)
			if err != nil {
				return err
			}
			if r.IsEmpty() {
				return ErrSelection
			}
			// Another tab may have displayed a newer reply. Never move its
			// marker backwards or implicitly mark a concurrent arrival read.
			_, err = tx.Ctx(ctx).Exec(`INSERT INTO okwhip_amanda_reads(actor,thread_ref,through_id) VALUES(?,?,?)
 ON CONFLICT(actor,thread_ref) DO UPDATE SET through_id=excluded.through_id
 WHERE okwhip_amanda_reads.through_id<excluded.through_id`, actor, in.ThreadID, through)
			if err != nil {
				return err
			}
		}
		r, err := tx.Ctx(ctx).GetOne(`WITH summary AS (
 SELECT coalesce(max(m.id),0) AS latest,`+amandaUnreadCount+` AS unread`+amandaInboxScope+`)
 SELECT summary.*,coalesce(i.draft_revision,0) AS draft_revision,coalesce(i.last_sync,0) AS last_sync,
 coalesce(i.sync_error,false) AS sync_error,coalesce(p.version,0) AS pref_version,
 coalesce(i.unmatched_count,0) AS unmatched_count,coalesce(i.backlog OR i.optout_before>0,false) catching_up,
 (SELECT coalesce(max(f.id),0) FROM okwhip_mail_feedback f WHERE f.actor=? AND f.mailbox=? AND f.line='outreach') AS feedback_revision
 FROM summary LEFT JOIN okwhip_amanda_inbox i ON i.actor=? LEFT JOIN okwhip_amanda_preferences p ON p.actor=?`,
			actor, a.status.Sender, actor, a.status.Sender, actor, actor)
		if err != nil {
			return err
		}
		out = AmandaInboxStatus{CatchingUp: r["catching_up"].Bool(), UnmatchedCount: r["unmatched_count"].Int64(), Unread: r["unread"].Int(), LastSync: r["last_sync"].Int64(), SyncError: r["sync_error"].Bool(),
			AutoSync: amandaSyncEnabled(), AIEnabled: amandaAIEnabled()}
		// An empty IMAP poll only refreshes last_sync, not the thread view.
		hash := sha256.Sum256([]byte(fmt.Sprintf("%d:%d:%d:%d:%d:%d:%t:%t:%s", actor, r["feedback_revision"].Int64(), r["latest"].Int64(), out.Unread, r["draft_revision"].Int64(), r["pref_version"].Int64(), out.AIEnabled, out.CatchingUp, a.now.In(officeTime).Format("2006-01-02"))))
		out.Revision = hex.EncodeToString(hash[:])
		return nil
	})
	if err != nil {
		return AmandaInboxStatus{}, safe(err)
	}
	return out, nil
}
