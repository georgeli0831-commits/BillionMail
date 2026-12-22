package outreach

import (
	"context"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"billionmail-core/internal/service/brokerhttp"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"github.com/gogf/gf/v2/database/gdb"
)

// The configured cloud model for other tools has no permission to read mail.
func amandaAIEnabled() bool { return false }

func amandaSyncEnabled() bool {
	return outreachsmtp.AmandaEnabled() && brokerhttp.Enabled() &&
		os.Getenv("BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED") == "true" &&
		os.Getenv(AmandaSelfTestScopeEnv) == "" && os.Getenv("OKWHIP_AB_TEST_RECIPIENTS") == ""
}

func activeInboxOwner(ctx context.Context, db gdb.DB, actor int64) bool {
	if !amandaSyncEnabled() || actor <= 0 || strconv.FormatInt(actor, 10) != os.Getenv(amandaOwnerEnv) {
		return false
	}
	roles, err := authz.ActiveRoles(ctx, db, actor)
	return err == nil && authz.HasRole(roles, "admin")
}

// The lease is shared by replicas and survives a process restart. No browser,
// session token, SMTP submission or stored address list is needed to poll.
func claimInboxScan(ctx context.Context, db gdb.DB, actor, now int64) bool {
	if !activeInboxOwner(ctx, db, actor) {
		return false
	}
	row, err := db.GetOne(ctx, `INSERT INTO okwhip_amanda_inbox(actor,next_sync) VALUES(?,?)
 ON CONFLICT(actor) DO UPDATE SET next_sync=EXCLUDED.next_sync
 WHERE okwhip_amanda_inbox.next_sync<=? RETURNING actor`, actor, now+120, now)
	return err == nil && !row.IsEmpty()
}

func RunAmandaInbox(ctx context.Context, db gdb.DB) {
	actor, err := strconv.ParseInt(os.Getenv(amandaOwnerEnv), 10, 64)
	if err != nil || actor <= 0 || !amandaSyncEnabled() {
		return
	}
	wake := make(chan struct{}, 1)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-wake:
				liveAmanda().sendPendingPresets(ctx, db, actor)
			}
		}
	}()
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			next := 30 * time.Second
			started := time.Now()
			if claimInboxScan(ctx, db, actor, started.Unix()) {
				scan, cancel := context.WithTimeout(ctx, 65*time.Second)
				err = syncAmandaInbox(scan, db, actor)
				cancel()
				// Historical reports run independently of the live inbox cursor.
				// Never use an archival scan as a trigger for replies.
				if err == nil {
					past, stop := context.WithTimeout(ctx, 40*time.Second)
					_ = liveAmanda().backfillReports(past, db, actor, readAliHistory)
					stop()
				}
				next = max(time.Second, 2*time.Minute-time.Since(started))
				if err == nil {
					select {
					case wake <- struct{}{}:
					default:
					}
				}
			}
			timer.Reset(next)
		}
	}
}

type presetReply struct {
	ID, Version int64
	Thread      string
}

// An owner enabling automation must never send against old history. Only new,
// matched, recent arrivals can create a one-use candidate. Ignore quoted
// copies of our opt-out footer when checking the customer's own text.
var stopRequest = regexp.MustCompile(`(?i)\b(unsubscribe|stop|remove me|opt[ -]?out|do not (email|contact)|don.t (email|contact)|no more (mail|emails)|not interested|spam|complaint)\b|退订|取消订阅|不要(再)?联系|拒收|勿扰|投诉|(?:暂无|暂时不|暂时无|目前不|没有)需(?:求|要)|\b(?:no (?:current )?need|not (?:right )?now|no thanks)\b`)

func holdAutomatic(l letter) bool {
	body := strings.ReplaceAll(l.Body, "To stop receiving these emails, reply \"unsubscribe\" or use this link:", "")
	return explicitOptOut(l) || strings.TrimSpace(body) == "" || stopRequest.MatchString(body) || stopRequest.MatchString(l.Subject)
}

func (a amandaSnapshot) queuePreset(ctx context.Context, tx gdb.TX, k messageKey, v outreachsmtp.AmandaInbound) error {
	if !amandaSyncEnabled() || v.ReceivedAt <= 0 || v.ReceivedAt > a.now.Unix() || v.ReceivedAt < a.now.Unix()-900 || holdAutomatic(letter{Body: v.Body, Subject: v.Subject}) {
		return nil
	}
	pref, err := loadAmandaPreferences(ctx, tx, a.actor)
	// Never lose an incoming message because optional automation is unavailable.
	if err != nil || pref.Mode != "preset" || v.ReceivedAt <= pref.Since {
		return nil
	}
	_, err = tx.Ctx(ctx).Exec(`INSERT INTO okwhip_amanda_preset_queue(actor,message_id,version,expires)
 SELECT actor,id,?,? FROM okwhip_amanda_messages WHERE actor=? AND event_key=? AND id>? AND direction='in'
 ON CONFLICT DO NOTHING`, pref.Version, v.ReceivedAt+900, a.actor, k.Event, pref.ThroughID)
	return err
}

// Consume once, before preparing a reply. A crash, hold or ambiguous result
// requires human review. Never retry on a later scan or another replica.
func (s amandaService) takePreset(ctx context.Context, db gdb.DB, actor int64) (presetReply, error) {
	var p presetReply
	row, err := db.GetOne(ctx, `WITH candidate AS (SELECT message_id FROM okwhip_amanda_preset_queue
 WHERE actor=? AND NOT EXISTS (SELECT 1 FROM okwhip_amanda_inbox i
 WHERE i.actor=okwhip_amanda_preset_queue.actor AND (i.backlog OR i.sync_error OR i.optout_before>0))
 ORDER BY message_id LIMIT 1 FOR UPDATE SKIP LOCKED)
 DELETE FROM okwhip_amanda_preset_queue q USING candidate c,okwhip_amanda_messages m
 WHERE q.actor=? AND q.message_id=c.message_id AND q.message_id=m.id AND m.actor=q.actor
 RETURNING q.message_id,q.version,m.thread_ref,q.expires`, actor, actor)
	if err != nil || row.IsEmpty() {
		return p, err
	}
	if row["expires"].Int64() <= s.now().Unix() {
		return p, ErrPreview
	}
	return presetReply{ID: row["message_id"].Int64(), Version: row["version"].Int64(), Thread: row["thread_ref"].String()}, nil
}

func (s amandaService) sendPendingPresets(ctx context.Context, db gdb.DB, actor int64) {
	for n := 0; n < 50 && ctx.Err() == nil; n++ {
		p, err := s.takePreset(ctx, db, actor)
		if err == ErrPreview {
			continue
		}
		if err != nil || p.ID == 0 {
			return
		}
		_, result, _ := s.replyDecision(ctx, db, actor, AmandaReplyInput{ThreadID: p.Thread}, "", &p)
		if result.State == "unknown" || result.State == "rejected" {
			return
		}
	}
}

func (a amandaSnapshot) automaticBody(ctx context.Context, db gdb.DB, tx gdb.TX, p presetReply, r gdb.Record, last letter) (string, error) {
	if !activeInboxOwner(ctx, db, a.actor) || p.ID <= 0 || p.ID != r["id"].Int64() || r["version"].Int64() != p.ID || holdAutomatic(last) {
		return "", ErrPaused
	}
	pref, err := loadAmandaPreferences(ctx, tx, a.actor)
	if err != nil || pref.Mode != "preset" || pref.Version != p.Version || p.ID <= pref.ThroughID || r["stamp"].Int64() <= pref.Since || r["stamp"].Int64() <= a.now.Unix()-900 {
		return "", ErrPaused
	}
	prior, err := tx.Ctx(ctx).GetOne(`SELECT 1 FROM okwhip_outreach_deliveries WHERE actor=? AND mailbox=? AND evidence->>'thread_ref'=? AND
 (evidence->>'reply_to_event'=? OR (evidence->>'automatic'='true' AND scheduled_at>=?)) LIMIT 1`, a.actor, a.status.Sender, p.Thread, strconv.FormatInt(p.ID, 10), a.now.Unix()-86400)
	if err != nil || !prior.IsEmpty() {
		return "", ErrPaused
	}
	return pref.Presets[pref.Selected].Body, nil
}
