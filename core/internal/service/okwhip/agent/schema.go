package agent

import "billionmail-core/internal/service/okwhip/customerbatch"

import (
	"billionmail-core/internal/service/email_template"
	"billionmail-core/internal/service/okwhip/authz"
	"context"
	"github.com/gogf/gf/v2/database/gdb"
)

func SchemaStatements() []string {
	return append(customerbatch.SchemaStatements(), append([]string{
		`CREATE TABLE IF NOT EXISTS okwhip_agent_tokens(id BIGSERIAL PRIMARY KEY,client_id VARCHAR(32) NOT NULL,account_id BIGINT NOT NULL,verifier CHAR(64) NOT NULL UNIQUE,scopes JSONB NOT NULL,expires_at BIGINT NOT NULL,revoked_at BIGINT NOT NULL DEFAULT 0,created_at BIGINT NOT NULL,updated_at BIGINT NOT NULL)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS okwhip_agent_client_active ON okwhip_agent_tokens(client_id) WHERE revoked_at=0`,
		`CREATE TABLE IF NOT EXISTS okwhip_agent_owner_audit(id BIGSERIAL PRIMARY KEY,actor_id BIGINT NOT NULL,idempotency_key VARCHAR(128) NOT NULL,input_hash CHAR(64) NOT NULL,action VARCHAR(24) NOT NULL,token_id BIGINT NOT NULL,created_at BIGINT NOT NULL,updated_at BIGINT NOT NULL,UNIQUE(actor_id,idempotency_key))`,
		`CREATE TABLE IF NOT EXISTS okwhip_agent_calls(id BIGSERIAL PRIMARY KEY,client_id VARCHAR(32) NOT NULL,token_id BIGINT NOT NULL,tool VARCHAR(64) NOT NULL,input_hash CHAR(64) NOT NULL,status VARCHAR(24) NOT NULL,result_ref VARCHAR(128) NOT NULL DEFAULT '',created_at BIGINT NOT NULL,updated_at BIGINT NOT NULL,completed_at BIGINT NOT NULL DEFAULT 0)`,
		`CREATE TABLE IF NOT EXISTS okwhip_agent_limits(id BIGSERIAL PRIMARY KEY,client_id VARCHAR(32) NOT NULL,window_start BIGINT NOT NULL,request_count INT NOT NULL DEFAULT 0,created_at BIGINT NOT NULL,updated_at BIGINT NOT NULL,UNIQUE(client_id,window_start))`,
	}, append(SearchSchemaStatements(), email_template.MCPDraftSchemaStatements()...)...)...)
}

// InitializeTx creates storage and least-privilege role metadata only. No account
// binding or token is created during startup.
func InitializeTx(ctx context.Context, tx gdb.TX) error {
	for _, statement := range SchemaStatements() {
		if _, err := tx.Exec(statement); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`INSERT INTO role(role_name,description,status) VALUES ('agent','Scoped MCP business tools',1) ON CONFLICT(role_name) DO NOTHING`); err != nil {
		return err
	}
	role, err := tx.GetOne(`SELECT role_id FROM role WHERE role_name='agent' AND status=1`)
	if err != nil {
		return err
	}
	if role.IsEmpty() {
		return ErrUnavailable
	}
	for _, action := range authz.AgentActions() {
		if _, err = tx.Exec(`INSERT INTO permission(permission_name,description,module,action,resource,status) VALUES (?, 'Scoped MCP business tool','okwhip','agent',?,1) ON CONFLICT(module,action,resource) DO NOTHING`, "okwhip_"+string(action), string(action)); err != nil {
			return err
		}
		permission, err := tx.GetOne(`SELECT permission_id FROM permission WHERE module='okwhip' AND action='agent' AND resource=?`, string(action))
		if err != nil {
			return err
		}
		if _, err = tx.Exec(`INSERT INTO role_permission(role_id,permission_id) VALUES (?,?) ON CONFLICT(role_id,permission_id) DO NOTHING`, role["role_id"].Int64(), permission["permission_id"].Int64()); err != nil {
			return err
		}
	}
	return nil
}
