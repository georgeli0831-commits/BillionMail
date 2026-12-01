package authz

import "github.com/gogf/gf/v2/database/gdb"

// LockActiveAgentTx checks the token subject's mutable account/role state,
// not just its issuer. The same rows used by ActiveRoles stay share-locked
// through the business commit, so an earlier disable/demotion is observed
// and a later one waits instead of racing a successful mutation.
func LockActiveAgentTx(tx gdb.TX, accountID int64) error {
	if accountID <= 0 {
		return ErrActionDenied
	}
	live, err := tx.GetValue(`SELECT count(*) FROM (
 SELECT 1 FROM account a
 JOIN account_role ar ON ar.account_id=a.account_id
 JOIN role r ON r.role_id=ar.role_id
 WHERE a.account_id=? AND a.status=1 AND r.status=1 AND r.role_name='agent'
 FOR SHARE OF a, ar, r) live`, accountID)
	if err != nil {
		return err
	}
	if live.Int() == 0 {
		return ErrActionDenied
	}
	return nil
}
