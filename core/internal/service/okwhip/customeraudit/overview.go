package customeraudit

import (
	"billionmail-core/internal/service/askai"
	"context"
	"os"
)

// KindCount is the live size of one kind and how many are logically archived.
type KindCount struct {
	Kind     string `json:"kind"`
	Total    int64  `json:"total"`
	Archived int64  `json:"archived"`
	// Available is false when the module that owns the table is not set up.
	Available bool `json:"available"`
}

type ModelChoice struct {
	Supplier string `json:"supplier"`
	Model    string `json:"model"`
	Title    string `json:"title"`
}

type Overview struct {
	PolicyVersion string        `json:"policy_version"`
	Kinds         []KindCount   `json:"kinds"`
	Runs          []Run         `json:"runs"`
	Models        []ModelChoice `json:"models"`
	// ScopeNote is shown verbatim: what this module reviews and what it does not.
	ScopeNote string `json:"scope_note"`
}

const scopeNote = "审查范围：客户开发中心 PostgreSQL 里的候选公司、潜客、公司联系人、原版联系人和 WhatsApp 身份。官网 D1 询盘本轮未同步，不在范围内。清理为本模块内的逻辑归档：原记录、来源、备注、历史关联、禁发名单和 WhatsApp 许可都不修改、不删除，可随时撤销。"

func (s *Store) Overview(ctx context.Context) (Overview, error) {
	out := Overview{PolicyVersion: PolicyVersion, Kinds: []KindCount{}, Models: listModels(), ScopeNote: scopeNote}
	for _, kind := range AllKinds {
		exists, err := s.DB.GetValue(ctx, `SELECT to_regclass(?) IS NOT NULL`, kindDefs[kind].table)
		if err != nil {
			return Overview{}, err
		}
		if !exists.Bool() {
			out.Kinds = append(out.Kinds, KindCount{Kind: kind})
			continue
		}
		total, err := s.DB.GetValue(ctx, `SELECT count(*) FROM `+kindDefs[kind].table)
		if err != nil {
			return Overview{}, err
		}
		archived, err := s.DB.GetValue(ctx, `SELECT count(*) FROM okwhip_customer_audit_archive WHERE kind=? AND active`, kind)
		if err != nil {
			return Overview{}, err
		}
		out.Kinds = append(out.Kinds, KindCount{Kind: kind, Total: total.Int64(), Archived: archived.Int64(), Available: true})
	}
	runs, err := s.Runs(ctx, 10)
	if err != nil {
		return Overview{}, err
	}
	out.Runs = runs
	return out, nil
}

// listModels reads only local saved settings; it never calls a provider.
func listModels() []ModelChoice {
	out := []ModelChoice{}
	entries, err := os.ReadDir(askai.SUPPLIER_CONFIG_PATH)
	if err != nil || len(entries) > 200 {
		return out
	}
	for _, entry := range entries {
		if !entry.IsDir() || !supplierPattern.MatchString(entry.Name()) {
			continue
		}
		models := askai.GetModelList(entry.Name())
		if len(models) > 200 {
			continue
		}
		for _, model := range models {
			if _, err := loadModel(entry.Name(), model.ModelId); err == nil && len(out) < 100 {
				out = append(out, ModelChoice{Supplier: entry.Name(), Model: model.ModelId, Title: model.Title})
			}
		}
	}
	return out
}
