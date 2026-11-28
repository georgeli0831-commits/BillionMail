package suppression

import (
	"context"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

// AcquirePublicOptOutTx always takes the exclusive policy gate, even while U1
// is off. It is for acceptance coordinators, before any token/contact row locks.
func AcquirePublicOptOutTx(ctx context.Context, tx gdb.TX) error {
	return acquire(ctx, tx, true)
}

// ApplyPublicOptOutTx is internal to public/system services, not an admin API.
// It intentionally works while issuance/enforcement flags are off and never
// creates storage. Call it before contact/BM2 locks; never upgrade a shared gate.
func ApplyPublicOptOutTx(ctx context.Context, tx gdb.TX, email, source, actor string) (Entry, bool, error) {
	if actor != "public" && actor != "system" {
		return Entry{}, false, &ValidationError{"public opt-out actor must be public or system"}
	}
	input, err := validateInput(Input{Kind: "email", Value: email, Reason: "unsubscribe", Source: source})
	if err != nil {
		return Entry{}, false, err
	}
	if err = AcquirePublicOptOutTx(ctx, tx); err != nil {
		return Entry{}, false, err
	}
	previous, err := tx.Ctx(ctx).GetOne(`SELECT * FROM okwhip_suppressions WHERE kind='email' AND value=?`, input.Value)
	if err != nil {
		return Entry{}, false, err
	}
	if !previous.IsEmpty() {
		return entryFromRow(previous), true, nil
	}
	entry, err := insertTx(tx.Ctx(ctx), input, time.Now().Unix(), actor)
	return entry, false, err
}
