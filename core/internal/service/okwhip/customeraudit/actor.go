package customeraudit

import (
	"context"
	"errors"

	"github.com/gogf/gf/v2/database/gdb"
)

// ErrActor means the acting account is no longer an active administrator.
var ErrActor = errors.New("仅管理员可以使用客户数据审查")

// liveAdminTx re-checks the actor inside the write transaction and keeps a
// share lock on the account, role link and role rows until commit. A
// deactivation committed before this point is seen here; one started after it
// waits until this transaction ends. So nothing commits for a revoked admin.
func liveAdminTx(tx gdb.TX, actor int64) error {
	if actor <= 0 {
		return ErrActor
	}
	n, err := tx.GetValue(`SELECT count(*) FROM (SELECT 1 FROM account a JOIN account_role ar ON ar.account_id=a.account_id JOIN role r ON r.role_id=ar.role_id
 WHERE a.account_id=? AND a.status=1 AND r.status=1 AND r.role_name='admin' FOR SHARE OF a, ar, r) live`, actor)
	if err != nil {
		return err
	}
	if n.Int() == 0 {
		return ErrActor
	}
	return nil
}

// liveAdmin is the same check outside a transaction, used before each paid
// model call.
func (s *Store) liveAdmin(ctx context.Context, actor int64) error {
	return s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error { return s.checkActor(tx, actor) })
}

func (s *Store) checkActor(tx gdb.TX, actor int64) error {
	if s.ActorCheck != nil {
		return s.ActorCheck(tx, actor)
	}
	return liveAdminTx(tx, actor)
}
