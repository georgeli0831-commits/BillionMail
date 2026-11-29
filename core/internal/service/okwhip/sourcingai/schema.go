package sourcingai

func SchemaStatements() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS okwhip_sourcing_ai_runs(
 id TEXT PRIMARY KEY,version INT NOT NULL DEFAULT 1,status TEXT NOT NULL,
 actor_id BIGINT NOT NULL,actor_label TEXT NOT NULL,actor_source TEXT NOT NULL,
 principal JSONB NOT NULL,input JSONB NOT NULL,strategy JSONB NOT NULL,companies JSONB NOT NULL,
 data JSONB NOT NULL,budget JSONB NOT NULL,cancel_requested BOOLEAN NOT NULL DEFAULT FALSE,
 worker_id TEXT NOT NULL DEFAULT '',lease_until BIGINT NOT NULL DEFAULT 0,
 created_at BIGINT NOT NULL,updated_at BIGINT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS okwhip_sourcing_ai_queue ON okwhip_sourcing_ai_runs(status,created_at)`,
		`CREATE TABLE IF NOT EXISTS okwhip_sourcing_ai_results(
 id BIGSERIAL PRIMARY KEY,run_id TEXT NOT NULL REFERENCES okwhip_sourcing_ai_runs(id),
 company_id BIGINT NOT NULL,data JSONB NOT NULL,created_at BIGINT NOT NULL,updated_at BIGINT NOT NULL,
 UNIQUE(run_id,company_id))`,
		`CREATE TABLE IF NOT EXISTS okwhip_sourcing_ai_audit(
 id BIGSERIAL PRIMARY KEY,action TEXT NOT NULL,actor_id BIGINT NOT NULL,actor_label TEXT NOT NULL,
 idempotency_key TEXT NOT NULL,input_hash TEXT NOT NULL,result JSONB NOT NULL,
 created_at BIGINT NOT NULL,updated_at BIGINT NOT NULL,UNIQUE(actor_id,idempotency_key))`,
		`CREATE TABLE IF NOT EXISTS okwhip_sourcing_ai_steps(
 id BIGSERIAL PRIMARY KEY,run_id TEXT NOT NULL REFERENCES okwhip_sourcing_ai_runs(id),company_id BIGINT NOT NULL,
 step TEXT NOT NULL,input_hash TEXT NOT NULL,status TEXT NOT NULL,safe_code TEXT NOT NULL,data JSONB NOT NULL,
 created_at BIGINT NOT NULL,updated_at BIGINT NOT NULL,UNIQUE(run_id,company_id,step))`,
		`CREATE TABLE IF NOT EXISTS okwhip_sourcing_ai_page_cache(
 id BIGSERIAL PRIMARY KEY,company_id BIGINT NOT NULL,url_hash TEXT NOT NULL,content_hash TEXT NOT NULL,
 context_hash TEXT NOT NULL,retrieved_at BIGINT NOT NULL,created_at BIGINT NOT NULL,updated_at BIGINT NOT NULL,UNIQUE(company_id,url_hash))`,
	}
}
