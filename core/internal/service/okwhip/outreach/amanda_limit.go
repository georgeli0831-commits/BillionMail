package outreach

import (
	"context"

	"github.com/gogf/gf/v2/database/gdb"
)

// This is a local ceiling for this mailbox. The provider's shared enterprise
// limits, health checks, individual recipient controls and approvals still apply.
type AmandaLimitChange struct {
	DailyLimit *int `json:"daily_limit"`
	Confirmed  bool `json:"confirmed"`
}

func SetAmandaLimit(ctx context.Context, db gdb.DB, actor int64, in AmandaLimitChange) (bool, error) {
	if !in.Confirmed || in.DailyLimit == nil || *in.DailyLimit < 0 || *in.DailyLimit > 2000 {
		return false, ErrPreview
	}
	err := liveAmanda().transaction(ctx, db, actor, AmandaLookup{}, func(ctx context.Context, tx gdb.TX, a amandaSnapshot) error {
		if !a.status.CanSetLimit {
			return ErrPaused
		}
		if a.status.CustomLimit == *in.DailyLimit {
			return nil
		}
		_, err := tx.Ctx(ctx).Exec("INSERT INTO okwhip_amanda_limits(actor,stamp,daily_limit) VALUES(?,?,?)", actor, a.now.Unix(), *in.DailyLimit)
		return err
	})
	return err == nil, safe(err)
}
