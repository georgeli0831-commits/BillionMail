package authz

import (
	"context"
	"fmt"
	"github.com/gogf/gf/v2/database/gdb"
	"golang.org/x/crypto/bcrypt"
)

type InitialAdmin struct {
	ID       int64
	Username string
	Created  bool
}
type Credentials func() (username, password string, err error)
type FreshAdminFinalizer func(context.Context, gdb.TX, InitialAdmin) error

// Initialize is transactional and never rewrites an existing account or token.
func Initialize(ctx context.Context, db gdb.DB, credentials Credentials, finalizers ...FreshAdminFinalizer) (result InitialAdmin, err error) {
	err = db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(2026112804)`); err != nil {
			return err
		}
		count, err := tx.GetCount(`SELECT COUNT(*) FROM account`)
		if err != nil {
			return err
		}
		if count == 0 {
			username, password, err := credentials()
			if err != nil {
				return err
			}
			if username == "" || password == "" {
				return fmt.Errorf("fresh administrator credentials required")
			}
			hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
			if err != nil {
				return err
			}
			if _, err = tx.Exec(`INSERT INTO role(role_name,description,status) VALUES ('admin','System administrator',1) ON CONFLICT(role_name) DO NOTHING`); err != nil {
				return err
			}
			role, err := tx.GetOne(`SELECT role_id FROM role WHERE role_name='admin' AND status=1`)
			if err != nil {
				return err
			}
			if role.IsEmpty() {
				return fmt.Errorf("active administrator role required")
			}
			account, err := tx.GetOne(`INSERT INTO account(username,password,email,status) VALUES (?,?,'',1) RETURNING account_id`, username, string(hash))
			if err != nil {
				return err
			}
			result = InitialAdmin{ID: account["account_id"].Int64(), Username: username, Created: true}
			if _, err = tx.Exec(`INSERT INTO account_role(account_id,role_id) VALUES (?,?)`, result.ID, role["role_id"].Int64()); err != nil {
				return err
			}
		} else {
			account, err := tx.GetOne(`SELECT a.account_id,a.username FROM account a JOIN account_role ar ON ar.account_id=a.account_id JOIN role r ON r.role_id=ar.role_id WHERE a.status=1 AND r.status=1 AND r.role_name='admin' ORDER BY a.account_id LIMIT 1`)
			if err != nil {
				return err
			}
			if account.IsEmpty() {
				return fmt.Errorf("existing active administrator binding required")
			}
			result = InitialAdmin{ID: account["account_id"].Int64(), Username: account["username"].String()}
		}
		if _, err = tx.Exec(`INSERT INTO role(role_name,description,status) VALUES ('readonly','Read-only aggregate statistics',1) ON CONFLICT(role_name) DO NOTHING`); err != nil {
			return err
		}
		role, err := tx.GetOne(`SELECT role_id FROM role WHERE role_name='readonly'`)
		if err != nil {
			return err
		}
		for index, endpoint := range ReadonlyEndpoints() {
			module, action, resource := Permission(endpoint)
			name := fmt.Sprintf("okwhip_bm4_aggregate_%d", index+1)
			if _, err = tx.Exec(`INSERT INTO permission(permission_name,description,module,action,resource,status) VALUES (?, ?, ?, ?, ?,1) ON CONFLICT(module,action,resource) DO NOTHING`, name, "Read aggregate statistics", module, action, resource); err != nil {
				return err
			}
			permission, err := tx.GetOne(`SELECT permission_id FROM permission WHERE module=? AND action=? AND resource=?`, module, action, resource)
			if err != nil {
				return err
			}
			if _, err = tx.Exec(`INSERT INTO role_permission(role_id,permission_id) VALUES (?,?) ON CONFLICT(role_id,permission_id) DO NOTHING`, role["role_id"].Int64(), permission["permission_id"].Int64()); err != nil {
				return err
			}
		}
		if result.Created {
			for _, finalize := range finalizers {
				if finalize != nil {
					if err := finalize(ctx, tx, result); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
	return
}
