package outreach

import (
	"context"
	"errors"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

const defaultAmandaInterval = 60

var (
	errBatchInterval = errors.New("还没到下一封的发送时间，请刷新额度后再核对")
	errPaceInput     = errors.New("发送间隔请填写 10 到 600 之间的整数秒")
	errPauseChanged  = errors.New("暂停原因已变化，请刷新后重新核对退信")
)

// Round up when recording SMTP completion. Truncating a Unix second could
// otherwise let the next envelope leave before the full interval elapsed.
func ceilSecond(t time.Time) int64 {
	if t.Nanosecond() == 0 {
		return t.Unix()
	}
	return t.Unix() + 1
}

// Count ordinary bounces once per envelope, independent of acknowledgements.
// Only an unacknowledged provider block can pause pacing. Its version must
// not change when another recipient bounces or the 24-hour count expires.
const amandaPauseQuery = `SELECT
 MAX(f.id) FILTER (WHERE f.kind='policy_rejection') AS version,
 BOOL_OR(f.reason='ali_frequency') AS frequency,
 BOOL_OR(f.reason='ali_spam') AS spam,
 COUNT(DISTINCT f.reference) FILTER (WHERE f.kind IN ('hard_bounce','soft_bounce')) AS bounced
 FROM okwhip_mail_feedback f JOIN okwhip_outreach_deliveries d
 ON d.reference=f.reference AND d.mailbox=f.mailbox
 WHERE f.line='outreach' AND f.mailbox=?
 AND ((f.kind='policy_rejection' AND f.id>? AND f.reason IN ('ali_frequency','ali_spam'))
   OR (f.kind IN ('hard_bounce','soft_bounce') AND f.stamp>? AND f.stamp<=?))
 AND d.evidence->>'amanda_review_id' IS NOT NULL AND d.state IN ('accepted','rejected')`

func (a *amandaSnapshot) loadPace(ctx context.Context, tx gdb.TX, last int64) error {
	st := &a.status
	cfg, err := tx.Ctx(ctx).GetOne("SELECT interval_seconds,resumed_through FROM okwhip_amanda_pacing ORDER BY id DESC LIMIT 1")
	if err != nil {
		return err
	}
	if !cfg.IsEmpty() {
		st.IntervalSeconds = cfg["interval_seconds"].Int()
		a.resumedThrough = cfg["resumed_through"].Int64()
	}
	if last > 0 && last+int64(st.IntervalSeconds) > a.now.Unix() {
		st.NextSendAt = last + int64(st.IntervalSeconds)
	}
	event, err := tx.Ctx(ctx).GetOne(amandaPauseQuery, st.Sender, a.resumedThrough,
		a.now.Add(-24*time.Hour).Unix(), a.now.Unix())
	if err != nil {
		return err
	}
	st.Bounce24h = event["bounced"].Int()
	switch {
	case event["frequency"].Bool() && event["spam"].Bool():
		st.PauseReason = "阿里邮箱限制了发送频率，并拦截了部分邮件。请先核对退信和发送方式。"
	case event["frequency"].Bool():
		st.PauseReason = "阿里邮箱限制了发送频率。请先核对退信和发送间隔。"
	case event["spam"].Bool():
		st.PauseReason = "阿里邮箱反垃圾系统拦截了邮件。请先核对内容和发送方式。"
	}
	st.BatchPaused = st.PauseReason != ""
	if st.BatchPaused {
		st.PauseVersion = event["version"].Int64()
	}
	return nil
}

// The batch-only gate must not grant or remove any independent safety hold
// (health, daily limit, pending submission, unsubscribe, approval, etc.).
func (st *AmandaStatus) applyBatchPause() {
	if st.BatchPaused && st.Enabled {
		st.Enabled = false
		st.BlockReason = st.PauseReason
	}
}

func (a amandaSnapshot) changePace(ctx context.Context, tx gdb.TX, in AmandaLimitChange) error {
	seconds, through := a.status.IntervalSeconds, a.resumedThrough
	if in.Resume {
		if !a.status.BatchPaused || in.PauseVersion <= 0 || in.PauseVersion != a.status.PauseVersion {
			return errPauseChanged
		}
		through = in.PauseVersion
		// Release never reactivates old work. Any already-claimed worker
		// must also present a proof signed after this acknowledgement.
		if _, err := tx.Ctx(ctx).Exec(`UPDATE okwhip_amanda_schedules SET state='stopped', updated_at=?,
 reason='退信异常，原任务已停止。请重新审核后安排。' WHERE actor=? AND state='pending'`, a.now.Unix(), a.actor); err != nil {
			return err
		}
	} else {
		if *in.IntervalSeconds == seconds {
			return nil
		}
		seconds = *in.IntervalSeconds
	}
	_, err := tx.Ctx(ctx).Exec(`INSERT INTO okwhip_amanda_pacing(actor,stamp,interval_seconds,resumed_through)
 VALUES(?,?,?,?)`, a.actor, a.now.Unix(), seconds, through)
	return err
}
