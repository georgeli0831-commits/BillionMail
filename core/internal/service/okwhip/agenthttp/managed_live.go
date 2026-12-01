package agenthttp

import (
	"context"
	"time"

	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"

	"github.com/gogf/gf/v2/database/gdb"
)

// managedClient lists the short-lived management clients whose calls commit
// only after managedLiveTx re-checks them inside the business transaction.
func managedClient(client string) bool {
	return authz.IsAcquisitionClient(client)
}

// managedLiveTx re-checks a managed token inside the business transaction,
// after any native lock wait: the token is still live and still holds the
// action, and its single issuer is still an active administrator. The token,
// issue record and issuer account/role rows stay share-locked until commit,
// so a revocation or demotion committed first is seen and rolls the write
// back, and one started later waits for this transaction to end.
//
// Boundary: this guards database writes only. An external call made before
// the completion (a search preview request) cannot be undone; paid calls in
// the runtime keep their own live check before each request.
func managedLiveTx(tx gdb.TX, p authz.Principal, action authz.Action) error {
	if !managedClient(p.ClientID) || p.TokenID <= 0 || p.AccountID <= 0 {
		return authz.ErrActionDenied
	}
	issuers, err := tx.GetAll(`SELECT o.actor_id FROM okwhip_agent_tokens t JOIN okwhip_agent_owner_audit o ON o.token_id=t.id AND o.action='issue'
 WHERE t.id=? AND t.account_id=? AND t.client_id=? AND t.revoked_at=0 AND t.expires_at>? AND t.scopes @> jsonb_build_array(CAST(? AS TEXT)) FOR SHARE OF t, o`,
		p.TokenID, p.AccountID, p.ClientID, time.Now().Unix(), string(action))
	if err != nil {
		return err
	}
	if len(issuers) != 1 || issuers[0]["actor_id"].Int64() <= 0 {
		return authz.ErrActionDenied
	}
	live, err := tx.GetValue(`SELECT count(*) FROM (SELECT 1 FROM account a JOIN account_role ar ON ar.account_id=a.account_id JOIN role r ON r.role_id=ar.role_id
 WHERE a.account_id=? AND a.status=1 AND r.status=1 AND r.role_name='admin' FOR SHARE OF a, ar, r) live`, issuers[0]["actor_id"].Int64())
	if err != nil {
		return err
	}
	if live.Int() == 0 {
		return authz.ErrActionDenied
	}
	return authz.LockActiveAgentTx(tx, p.AccountID)
}

// finishCall records the call's completion in the business transaction,
// re-checking managed tokens first.
func finishCall(ctx context.Context, tx gdb.TX, p authz.Principal, action authz.Action, call agent.Call, ref string) error {
	if managedClient(p.ClientID) {
		if err := managedLiveTx(tx, p, action); err != nil {
			return err
		}
	}
	return agent.FinishTx(ctx, tx, call, ref)
}
