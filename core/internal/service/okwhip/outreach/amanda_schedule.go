package outreach

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

var (
	ErrScheduleTime    = errors.New("请选择 1 分钟后、30 天以内的发送时间，再重新预览")
	ErrScheduleChanged = errors.New("这项定时发送已经开始或结束，请刷新查看")
	ErrScheduleOverlap = errors.New("这些收件人中有人已定时，请先检查待发送的任务")
)

type AmandaScheduleRequest struct {
	Action      string       `json:"action"`
	ID          int64        `json:"id,omitempty"`
	Confirmed   bool         `json:"confirmed,omitempty"`
	Fingerprint string       `json:"fingerprint,omitempty"`
	Draft       *AmandaDraft `json:"draft,omitempty"`
}
type AmandaScheduleItem struct {
	Channel  string `json:"channel,omitempty"`
	StopAt   int64  `json:"stop_at,omitempty"`
	ID       int64  `json:"id"`
	SendAt   int64  `json:"send_at"`
	Subject  string `json:"subject"`
	Total    int    `json:"total"`
	Accepted int    `json:"accepted"`
	State    string `json:"state"`
	Reason   string `json:"reason"`
}
type AmandaScheduleResult struct {
	ID    int64                `json:"id,omitempty"`
	Items []AmandaScheduleItem `json:"items"`
}
type scheduledCopy struct {
	Draft       AmandaDraft `json:"draft"`
	Fingerprint string      `json:"fingerprint"`
}
type scheduledJob struct {
	AmandaScheduleItem
	refused int
	skipped int // Only the active worker can advance. Interrupted jobs never restart.
	created int64
	hash    string
	copy    scheduledCopy
}

func validScheduleTime(now time.Time, stamp int64) bool {
	return stamp >= now.Unix()+60 && stamp <= now.Add(30*24*time.Hour).Unix()
}

// A later UTC day has its own sending limit. A preview never reserves credit.
// Keep all other holds intact. The worker always checks live quota again.
func (a *amandaSnapshot) projectQuota(sendAt int64) {
	if sendAt/86400 > a.now.Unix()/86400 {
		a.status.Remaining = a.status.DailyLimit
		if a.quotaOnly && a.status.DailyLimit > 0 {
			a.status.Enabled = true
			a.status.BlockReason = ""
		}
	}
}
func scheduleHash(proof string) string {
	sum := sha256.Sum256([]byte(proof))
	return hex.EncodeToString(sum[:])
}
func (j scheduledJob) aad(actor int64) []byte {
	return []byte(fmt.Sprintf("okwhip:amanda:schedule:v1:%d:%d:%d:%d:%s", actor, j.SendAt, j.created, j.Total, j.hash))
}
func readScheduled(actor int64, row gdb.Record) (scheduledJob, error) {
	j := scheduledJob{AmandaScheduleItem: AmandaScheduleItem{
		ID: row["id"].Int64(), SendAt: row["send_at"].Int64(), State: row["state"].String(), Reason: row["reason"].String(),
		Total: row["total"].Int(), Accepted: row["accepted"].Int(),
	}, created: row["created_at"].Int64(), hash: row["proof_hash"].String()}
	if openAmandaDraft(row["payload"].String(), j.aad(actor), &j.copy) != nil ||
		j.copy.Draft.SendAt != j.SendAt || j.Total != len(j.copy.Draft.Recipients) || scheduleHash(j.copy.Fingerprint) != j.hash {
		return j, ErrUnavailable
	}
	j.StopAt, j.Channel = j.copy.Draft.StopAt, j.copy.Draft.Channel
	j.Subject = j.copy.Draft.Subject
	return j, nil
}

func AmandaSchedule(ctx context.Context, db gdb.DB, actor int64, in AmandaScheduleRequest) (AmandaScheduleResult, error) {
	return liveAmanda().schedule(ctx, db, actor, in)
}
func (s amandaService) schedule(ctx context.Context, db gdb.DB, actor int64, in AmandaScheduleRequest) (AmandaScheduleResult, error) {
	out := AmandaScheduleResult{Items: []AmandaScheduleItem{}}
	if actor <= 0 || db == nil || strconv.FormatInt(actor, 10) != os.Getenv(amandaOwnerEnv) {
		return out, ErrPermission
	}
	readonly := in.Draft == nil && in.Fingerprint == "" && !in.Confirmed
	switch in.Action {
	case "list":
		if !readonly || in.ID != 0 {
			return out, ErrRequest
		}
	case "cancel":
		if !readonly || in.ID < 1 {
			return out, ErrRequest
		}
		row, err := db.GetOne(ctx, `UPDATE okwhip_amanda_schedules SET state='cancelled',updated_at=?
   WHERE actor=? AND id=? AND state='pending' RETURNING id`, s.now().Unix(), actor, in.ID)
		if err != nil {
			return out, safe(err)
		}
		if row.IsEmpty() {
			return out, ErrScheduleChanged
		}
		out.ID = in.ID
	case "create":
		if !in.Confirmed || in.ID != 0 || in.Draft == nil || len(in.Fingerprint) > 96 || in.Fingerprint == "" {
			return out, ErrPreview
		}
		if !activeInboxOwner(ctx, db, actor) {
			return out, ErrPermission
		}
		err := s.transaction(ctx, db, actor, in.Draft.lookup(), func(ctx context.Context, tx gdb.TX, a amandaSnapshot) error {
			d := *in.Draft
			if !validScheduleTime(a.now, d.SendAt) {
				return ErrScheduleTime
			}
			expiry, err := checkExpiry(in.Fingerprint, a.now, amandaTTL)
			if err != nil {
				return err
			}
			a.projectQuota(d.SendAt)
			p, _, _, err := a.reviewDraft(ctx, tx, d, nil, expiry)
			if err != nil {
				return err
			}
			if !p.Enabled || !hmac.Equal([]byte(p.Fingerprint), []byte(in.Fingerprint)) {
				return ErrPreview
			}
			job := scheduledJob{AmandaScheduleItem: AmandaScheduleItem{SendAt: d.SendAt, Total: len(d.Recipients)}, created: a.now.Unix(), hash: scheduleHash(in.Fingerprint), copy: scheduledCopy{d, in.Fingerprint}}
			// A retry of a confirmed preview can only refer to its original job.
			prior, err := tx.Ctx(ctx).GetOne("SELECT id,state FROM okwhip_amanda_schedules WHERE actor=? AND proof_hash=?", actor, job.hash)
			if err != nil {
				return err
			}
			if !prior.IsEmpty() {
				if prior["state"].String() != "pending" {
					return ErrScheduleChanged
				}
				out.ID = prior["id"].Int64()
				return nil
			}
			active, err := tx.Ctx(ctx).GetAll("SELECT * FROM okwhip_amanda_schedules WHERE actor=? AND state IN ('pending','running')", actor)
			if err != nil {
				return err
			}
			addresses := map[string]bool{}
			for _, addr := range d.Recipients {
				addresses[strings.ToLower(addr)] = true
			}
			for _, row := range active {
				existing, err := readScheduled(actor, row)
				if err != nil {
					return err
				}
				for _, addr := range existing.copy.Draft.Recipients {
					if addresses[strings.ToLower(addr)] {
						return ErrScheduleOverlap
					}
				}
			}
			sealed, err := sealAmandaDraft(job.copy, job.aad(actor))
			if err != nil {
				return err
			}
			if !s.now().Before(time.Unix(expiry, 0)) || s.now().Unix() >= job.SendAt {
				return ErrScheduleTime
			}
			row, err := tx.Ctx(ctx).GetOne(`INSERT INTO okwhip_amanda_schedules(actor,send_at,created_at,updated_at,state,total,payload,proof_hash)
    VALUES(?,?,?,?,'pending',?,?,?) RETURNING id`, actor, job.SendAt, job.created, job.created, job.Total, sealed, job.hash)
			if err != nil {
				return err
			}
			out.ID = row["id"].Int64()
			if out.ID <= 0 {
				return ErrUnavailable
			}
			return nil
		})
		if err != nil {
			return out, safe(err)
		}
	default:
		return out, ErrRequest
	}
	// All pending jobs remain cancellable. Limit the history, not the active queue.
	rows, err := db.GetAll(ctx, `SELECT * FROM okwhip_amanda_schedules WHERE actor=? AND
  (state IN ('pending','running') OR id=? OR id IN (SELECT id FROM okwhip_amanda_schedules
  WHERE actor=? AND state NOT IN ('pending','running') ORDER BY updated_at DESC,id DESC LIMIT 20))
  ORDER BY CASE WHEN state IN ('pending','running') THEN send_at END ASC NULLS LAST,updated_at DESC,id DESC`, actor, out.ID, actor)
	if err != nil {
		return out, safe(err)
	}
	for _, row := range rows {
		j, err := readScheduled(actor, row)
		if err != nil {
			j.Subject = "暂时无法读取标题"
		}
		out.Items = append(out.Items, j.AmandaScheduleItem)
	}
	return out, nil
}
