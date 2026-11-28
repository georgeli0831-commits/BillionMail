package authz

import (
	"context"
	"fmt"
	"github.com/gogf/gf/v2/database/gdb"
)

// ActiveRoles never grants from JWT claims or a role cache.
func ActiveRoles(ctx context.Context, db gdb.DB, accountID int64) ([]string, error) {
	account, err := db.GetOne(ctx, "SELECT account_id,status FROM account WHERE account_id=?", accountID)
	if err != nil {
		return nil, err
	}
	if account.IsEmpty() || account["status"].Int() != 1 {
		return nil, fmt.Errorf("inactive account")
	}
	rows, err := db.GetAll(ctx, `SELECT r.role_name FROM role r JOIN account_role ar ON r.role_id=ar.role_id WHERE ar.account_id=? AND r.status=1`, accountID)
	if err != nil {
		return nil, err
	}
	roles := make([]string, 0, len(rows))
	for _, row := range rows {
		roles = append(roles, row["role_name"].String())
	}
	if len(roles) == 0 {
		return nil, fmt.Errorf("no active role")
	}
	return roles, nil
}

func HasRole(roles []string, name string) bool {
	for _, role := range roles {
		if role == name {
			return true
		}
	}
	return false
}

// Permission tuples use a bounded resource name independent of the URL length.
func Permission(endpoint Endpoint) (module, action, resource string) {
	for index, candidate := range ReadonlyEndpoints() {
		if endpoint == candidate {
			return "okwhip", "read", fmt.Sprintf("bm4_aggregate_%d", index+1)
		}
	}
	return "", "", ""
}
