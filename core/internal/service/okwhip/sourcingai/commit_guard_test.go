package sourcingai

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"errors"
	"testing"
	"time"
)

func TestEvidenceCommitRechecksResearchAndArchivedStrategy(t *testing.T) {
	for _, changed := range []string{"active_control", "research_disabled", "strategy_archived"} {
		t.Run(changed, func(t *testing.T) {
			f := newAIFixture(t)
			ctx := context.Background()
			_, err := f.store.Start(ctx, f.input("research"), f.p, f.actor("commit-guard-start"))
			if err != nil {
				t.Fatal(err)
			}
			j, err := f.store.claim(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if changed == "research_disabled" {
				t.Setenv("BILLIONMAIL_OKWHIP_U5_RESEARCH_ENABLED", "false")
			} else if changed == "strategy_archived" {
				f.exec(t, `UPDATE okwhip_sourcing_strategies SET status='archived' WHERE id=?`, f.strategy.ID)
			}
			input := sourcing.EvidenceInput{Kind: "web_page", Field: "products", Value: "whipped cream", Label: "fact", SourceURL: "https://example.com/", Excerpt: "whipped cream", RetrievedAt: time.Now().Unix()}
			actor := f.store.stepActor(j, f.company.Company.ID, "guarded_evidence", input)
			_, err = sourcing.NewStore(f.db).AddEvidence(ctx, f.company.Company.ID, f.company.Company.Version, input, actor)
			if changed == "active_control" {
				if err != nil || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_evidence`) != 1 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_steps`) != 1 {
					t.Fatal("valid control evidence did not reach atomic completion", err)
				}
				return
			}
			want := ErrConflict
			if changed == "research_disabled" {
				want = ErrNotConfigured
			}
			if !errors.Is(err, want) {
				t.Fatal("commit guard returned a different validation error", err)
			}
			if f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_evidence`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_steps`) != 0 {
				t.Fatal("commit guard did not roll back evidence and audit together")
			}
			current, err := sourcing.NewStore(f.db).GetCompany(ctx, f.company.Company.ID)
			if err != nil || current.Company.Version != f.company.Company.Version {
				t.Fatal("failed evidence commit changed company version")
			}
		})
	}
}
