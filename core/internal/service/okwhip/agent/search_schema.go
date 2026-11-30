package agent

// Additive metadata only: existing identities, scopes, calls and business data
// are neither rewritten nor granted any newly introduced permission.
func SearchSchemaStatements() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS okwhip_agent_search_daily(id BIGSERIAL PRIMARY KEY,client_id VARCHAR(32) NOT NULL,day_start BIGINT NOT NULL,request_count INT NOT NULL DEFAULT 0 CHECK(request_count>=0),created_at BIGINT NOT NULL,updated_at BIGINT NOT NULL,UNIQUE(client_id,day_start))`,
		`CREATE TABLE IF NOT EXISTS okwhip_agent_search_attempts(id BIGSERIAL PRIMARY KEY,client_id VARCHAR(32) NOT NULL,token_id BIGINT NOT NULL,call_id BIGINT NOT NULL,request_hash CHAR(64) NOT NULL,input_hash CHAR(64) NOT NULL,provider VARCHAR(16) NOT NULL,day_start BIGINT NOT NULL,status VARCHAR(24) NOT NULL,created_at BIGINT NOT NULL,updated_at BIGINT NOT NULL,UNIQUE(client_id,request_hash))`,
	}
}
