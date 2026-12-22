package outreach

import (
	"context"

	"github.com/gogf/gf/v2/database/gdb"
)

// This is a local ceiling for this mailbox. The provider's shared enterprise
// limits, health checks, individual recipient controls and approvals still apply.
type AmandaLimitChange struct {
	DailyLimit      *int  `json:"daily_limit,omitempty"`
	IntervalSeconds *int  `json:"interval_seconds,omitempty"`
	Resume          bool  `json:"resume,omitempty"`
	PauseVersion    int64 `json:"pause_version,omitempty"`
	Confirmed       bool  `json:"confirmed"`
}

func SetAmandaLimit(ctx context.Context, db gdb.DB, actor int64, in AmandaLimitChange) (bool, error) {
	if !in.Confirmed || (!in.Resume && in.PauseVersion != 0) {
		return false, ErrPreview
	}
	switch {
	case in.Resume:
		if in.DailyLimit != nil || in.IntervalSeconds != nil || in.PauseVersion <= 0 {
			return false, ErrPreview
		}
	case in.IntervalSeconds != nil:
		if in.DailyLimit != nil || *in.IntervalSeconds < 10 || *in.IntervalSeconds > 600 {
			return false, errPaceInput
		}
	case in.DailyLimit == nil || *in.DailyLimit < 0 || *in.DailyLimit > 2000:
		return false, ErrPreview
	}
	err := liveAmanda().withPolicy(ctx, db, actor, AmandaLookup{}, in.Resume, func(ctx context.Context, tx gdb.TX, a amandaSnapshot) error {
		if !a.status.CanSetLimit {
			return ErrPaused
		}
		if in.Resume || in.IntervalSeconds != nil {
			return a.changePace(ctx, tx, in)
		}
		if a.status.CustomLimit == *in.DailyLimit {
			return nil
		}
		_, err := tx.Ctx(ctx).Exec("INSERT INTO okwhip_amanda_limits(actor,stamp,daily_limit) VALUES(?,?,?)", actor, a.now.Unix(), *in.DailyLimit)
		return err
	})
	return err == nil, safe(err)
}
