package sourcing

func ImportFactSchemaStatements() []string {
	return []string{
		`CREATE UNIQUE INDEX IF NOT EXISTS okwhip_import_member_identity ON okwhip_sourcing_import_members(id,company_id,batch_id,source_row)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS okwhip_import_evidence_identity ON okwhip_sourcing_evidence(id,company_id)`,
		`CREATE TABLE IF NOT EXISTS okwhip_sourcing_import_fact_keys (
 id BIGSERIAL PRIMARY KEY,company_id BIGINT NOT NULL,semantic_sha256 CHAR(64) NOT NULL,
 semantic_data JSONB NOT NULL,evidence_id BIGINT NOT NULL,created_at BIGINT NOT NULL,updated_at BIGINT NOT NULL,
 UNIQUE(company_id,semantic_sha256),FOREIGN KEY(evidence_id,company_id) REFERENCES okwhip_sourcing_evidence(id,company_id))`,
		`CREATE TABLE IF NOT EXISTS okwhip_sourcing_import_evidence_sources (
 id BIGSERIAL PRIMARY KEY,member_id BIGINT NOT NULL,company_id BIGINT NOT NULL,
 batch_id BIGINT NOT NULL,source_row INTEGER NOT NULL,evidence_id BIGINT NOT NULL,
 created_at BIGINT NOT NULL,updated_at BIGINT NOT NULL,UNIQUE(member_id,evidence_id),
 FOREIGN KEY(member_id,company_id,batch_id,source_row) REFERENCES okwhip_sourcing_import_members(id,company_id,batch_id,source_row),
 FOREIGN KEY(evidence_id,company_id) REFERENCES okwhip_sourcing_evidence(id,company_id))`,
		`CREATE INDEX IF NOT EXISTS okwhip_import_evidence_sources_lookup ON okwhip_sourcing_import_evidence_sources(company_id,evidence_id,batch_id,source_row)`,
		`CREATE OR REPLACE FUNCTION okwhip_import_source_immutable() RETURNS TRIGGER LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'import evidence source links are immutable'; END; $$`,
		`DROP TRIGGER IF EXISTS okwhip_import_source_immutable ON okwhip_sourcing_import_evidence_sources`,
		`CREATE TRIGGER okwhip_import_source_immutable BEFORE UPDATE OR DELETE ON okwhip_sourcing_import_evidence_sources FOR EACH ROW EXECUTE FUNCTION okwhip_import_source_immutable()`,
		`CREATE OR REPLACE FUNCTION okwhip_import_source_observation() RETURNS TRIGGER LANGUAGE plpgsql AS $$ BEGIN
 IF EXISTS(SELECT 1 FROM okwhip_sourcing_evidence e JOIN okwhip_sourcing_imports i ON i.id=NEW.batch_id
 WHERE e.id=NEW.evidence_id AND e.company_id=NEW.company_id AND
 (e.data->>'label'<>'fact' OR e.data->>'kind'<>CASE WHEN i.source_kind='customs' THEN 'customs_shipment' ELSE 'open_data_row' END
 OR (e.data->>'retrieved_at' ~ '^[1-9][0-9]*$' AND e.data->>'retrieved_at'<>i.retrieved_at::text)))
 THEN RAISE EXCEPTION 'import fact observation does not match source batch'; END IF; RETURN NEW; END; $$`,
		`DROP TRIGGER IF EXISTS okwhip_import_source_observation ON okwhip_sourcing_import_evidence_sources`,
		`CREATE TRIGGER okwhip_import_source_observation BEFORE INSERT ON okwhip_sourcing_import_evidence_sources FOR EACH ROW EXECUTE FUNCTION okwhip_import_source_observation()`,
		// Historical facts remain separate rows. Only their original, company-owned
		// import references are restored; comments/inferences are never folded.
		`INSERT INTO okwhip_sourcing_import_evidence_sources(member_id,company_id,batch_id,source_row,evidence_id,created_at,updated_at)
 SELECT m.id,e.company_id,m.batch_id,m.source_row,e.id,e.created_at,e.updated_at
 FROM okwhip_sourcing_evidence e JOIN okwhip_sourcing_import_members m ON m.company_id=e.company_id
 AND e.data->>'import_batch_id'=m.batch_id::text AND e.data->>'import_row'=m.source_row::text JOIN okwhip_sourcing_imports i ON i.id=m.batch_id
 WHERE e.data->>'label'='fact' AND e.data->>'kind'=CASE WHEN i.source_kind='customs' THEN 'customs_shipment' ELSE 'open_data_row' END
 AND (COALESCE(e.data->>'retrieved_at','0')='0' OR e.data->>'retrieved_at'=i.retrieved_at::text)
 ON CONFLICT(member_id,evidence_id) DO NOTHING`,
	}
}
