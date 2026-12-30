package outreach

import (
	"context"
	"os"
	"strconv"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

const scheduleGrace = 15 * time.Minute

// A scheduled approval is a separate capability from the browser preview.
// Its original signature must have been fresh when it was sealed. Check it
// against the live snapshot in dispatchOne, never re-sign changed content.
func (j scheduledJob) admit(ctx context.Context, tx gdb.TX, actor int64, c AmandaConfirm, now time.Time) (int64, int64, error) {
	index := *c.Index
	// A continuously running job ends at its owner's optional cutoff, not
	// after a fixed number of hours. A late start still fails closed.
	deadline := c.StopAt
	if index == 0 {
		deadline = time.Unix(j.SendAt, 0).Add(scheduleGrace).Unix()
	}
	if j.ID < 1 || index != j.Accepted+j.skipped || j.SendAt != c.SendAt || !validScheduleTime(time.Unix(j.created, 0), c.SendAt) ||
		j.hash != scheduleHash(c.Fingerprint) || now.Unix() < j.SendAt || (deadline != 0 && now.Unix() >= deadline) {
		return 0, 0, ErrScheduleTime
	}
	expiry, err := checkExpiry(c.Fingerprint, time.Unix(j.created, 0), amandaTTL)
	if err != nil {
		return 0, 0, err
	}
	row, err := tx.Ctx(ctx).GetOne(`SELECT id FROM okwhip_amanda_schedules
  WHERE actor=? AND id=? AND proof_hash=? AND send_at=? AND state='running' AND accepted=? FOR UPDATE`,
		actor, j.ID, j.hash, j.SendAt, j.Accepted)
	if err != nil || row.IsEmpty() {
		return 0, 0, ErrScheduleChanged
	}
	return expiry, deadline, nil
}

// An atomic hand-off arbitrates cancellation and concurrent workers. A lost
// process can have handed a message to SMTP. Never put a running job back
// into the pending queue, even if no accepted receipt has appeared yet.
func (s amandaService) takeScheduled(ctx context.Context, db gdb.DB, actor int64) (scheduledJob, bool) {
	var row gdb.Record
	err := db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if _, err := tx.Ctx(ctx).Exec("SELECT pg_advisory_xact_lock(?)", int64(0x4f57414d534348)); err != nil {
			return err
		}
		now := s.now().Unix()
		if _, err := tx.Ctx(ctx).Exec(`UPDATE okwhip_amanda_schedules SET state='stopped',reason='任务中断，请先核对发送回执。',updated_at=? WHERE actor=? AND state='running' AND updated_at<?`, now, actor, now-180); err != nil {
			return err
		}
		var err error
		row, err = tx.Ctx(ctx).GetOne(`UPDATE okwhip_amanda_schedules SET state='running',updated_at=?
   WHERE id=(SELECT id FROM okwhip_amanda_schedules WHERE actor=? AND state='pending' AND send_at<=?
    ORDER BY send_at,id LIMIT 1) AND state='pending'
    AND NOT EXISTS(SELECT 1 FROM okwhip_amanda_schedules WHERE actor=? AND state='running') RETURNING *`, now, actor, now, actor)
		return err
	})
	if err != nil || row.IsEmpty() {
		return scheduledJob{}, false
	}
	j, err := readScheduled(actor, row)
	if err != nil {
		s.updateSchedule(db, actor, j, "stopped", "无法核对已审核内容，请重新安排。", 0)
		return scheduledJob{}, false
	}
	return j, true
}
func (s amandaService) updateSchedule(db gdb.DB, actor int64, j scheduledJob, state, reason string, delta int) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	row, err := db.GetOne(ctx, `UPDATE okwhip_amanda_schedules SET state=?,reason=?,updated_at=?,accepted=accepted+?
 WHERE actor=? AND id=? AND state='running' AND proof_hash=? AND accepted=? RETURNING id`,
		state, reason, s.now().Unix(), delta, actor, j.ID, j.hash, j.Accepted)
	return err == nil && !row.IsEmpty()
}

func (s amandaService) waitScheduled(ctx context.Context, delay time.Duration) error {
	if s.wait != nil {
		return s.wait(ctx, delay)
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (s amandaService) runScheduled(ctx context.Context, db gdb.DB, actor int64) {
	claim, done := context.WithTimeout(ctx, 10*time.Second)
	j, ok := s.takeScheduled(claim, db, actor)
	done()
	if !ok {
		return
	}
	stop := func(reason string) { s.updateSchedule(db, actor, j, "stopped", reason, 0) }
	if s.now().Unix() >= j.SendAt+int64(scheduleGrace/time.Second) {
		stop("已错过发送时间，请重新安排。")
		return
	}
	for i := 0; i < j.Total; {
		if j.copy.Draft.expired(s.now()) {
			stop("已到发送截止时间，未发送部分不会自动补发。")
			return
		}
		if ctx.Err() != nil {
			stop("服务已停止，请先核对回执。")
			return
		}
		confirm := AmandaConfirm{AmandaDraft: j.copy.Draft, Fingerprint: j.copy.Fingerprint, Confirmed: true, Index: &i}
		receipt, err := s.dispatchOne(ctx, db, actor, confirm, &j)
		if err == errBatchInterval {
			// Only a pre-reservation wait can return here. Renew the claim
			// during long intervals, sleeping outside the DB transaction, then
			// recheck the full proof, feedback, quota and deadline.
			until := receipt.NextSendAt
			if j.StopAt > 0 && until >= j.StopAt {
				stop("按当前间隔会超过截止时间，未发送部分不会自动补发。")
				return
			}
			delay := min(30*time.Second, time.Unix(until, 0).Sub(s.now()))
			if delay > 0 && s.waitScheduled(ctx, delay) != nil {
				stop("服务已停止，请先核对回执。")
				return
			}
			if !s.updateSchedule(db, actor, j, "running", "", 0) {
				return
			}
			continue
		}
		if err != nil {
			reason := "名单、额度或发件设置有变化，请核对后重新安排。"
			if err == errCampaignWindow {
				reason = "已到发送截止时间，未发送部分不会自动补发。"
			}
			if err == ErrPermission {
				reason = "发送权限已变化，请核对回执。"
			}
			if err == ErrSelection || err == ErrStopped {
				reason = "有退订、禁联或待确认的记录，请重新核对名单。"
			}
			if err == ErrPaused || err == ErrQuota {
				reason = "可用额度不足或邮箱暂停，请核对回执。"
			}
			stop(reason)
			return
		}
		delta := 1
		if receipt.skippableFailure() {
			delta = 0
			j.skipped++
			if !receipt.invalidAddress() {
				j.refused++
			}
		} else if receipt.State != "accepted" {
			stop(receipt.stopReason())
			return
		}
		state := "running"
		reason := ""
		if j.skipped > j.refused {
			reason = "已跳过 " + strconv.Itoa(j.skipped-j.refused) + " 个无效地址。"
		}
		if j.refused > 0 {
			reason += "服务器未受理 " + strconv.Itoa(j.refused) + " 封。"
		}
		if i+1 == j.Total {
			state = "completed"
		}
		if !s.updateSchedule(db, actor, j, state, reason, delta) {
			return
		}
		j.Accepted += delta
		i++
	}
}

func RunAmandaSchedules(ctx context.Context, db gdb.DB) {
	actor, err := strconv.ParseInt(os.Getenv(amandaOwnerEnv), 10, 64)
	if err != nil || actor < 1 || db == nil || !amandaSyncEnabled() {
		return
	}
	timer := time.NewTicker(10 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			s := liveAmanda()
			s.runScheduled(ctx, db, actor)
		}
	}
}
