package sourcing

func LabelSchemaStatements() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS okwhip_sourcing_labels (
 id BIGSERIAL PRIMARY KEY, version INTEGER NOT NULL DEFAULT 1,
 kind TEXT NOT NULL CHECK(kind IN ('company_type','industry','product')),
 normalized_label TEXT NOT NULL, label TEXT NOT NULL,
 status TEXT NOT NULL DEFAULT 'active' CHECK(status IN ('active','archived')),
 created_by BIGINT NOT NULL, created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL,
 UNIQUE(kind,normalized_label))`,
		`CREATE INDEX IF NOT EXISTS okwhip_sourcing_labels_lookup ON okwhip_sourcing_labels(kind,status,id)`,
	}
}
