package sourcingai

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func TestFocusedPGMCPRequiresSeparateLiveActionScopes(t *testing.T) {
	f := focusedFixture(t)
	ctx := context.Background()
	denied := authz.WhatsAppAcquisitionStart
	f.store.authorize = func(_ context.Context, _ authz.Principal, action authz.Action) error {
		if action == denied {
			return authz.ErrActionDenied
		}
		return nil
	}
	p := f.p
	p.Channel = "mcp"
	p.ClientID = "synthetic-focused"
	actor := f.actor("focused-mcp-start")
	actor.Source = "mcp"
	actor.Owner = false
	actor.AfterTx = func(context.Context, gdb.TX, any) error { return nil }
	input := f.input("screen")
	input.TargetChannel = targetWhatsApp
	if _, err := f.store.Start(ctx, input, p, actor); !errors.Is(err, authz.ErrActionDenied) {
		t.Fatal("U5 scope alone gained focused task", err)
	}
	denied = ""
	run, err := f.store.Start(ctx, input, p, actor)
	if err != nil {
		t.Fatal(err)
	}
	denied = authz.WhatsAppAcquisitionGet
	if got, err := f.store.Get(ctx, run.ID, p); !errors.Is(err, authz.ErrActionDenied) || got.ID != "" {
		t.Fatal("get bypassed focused scope or returned private task", err)
	}
	denied = authz.WhatsAppAcquisitionResults
	if _, err := f.store.Result(ctx, run.ID, p); !errors.Is(err, authz.ErrActionDenied) {
		t.Fatal("result bypassed focused scope", err)
	}
	denied = authz.WhatsAppAcquisitionStart
	actor.IdempotencyKey = "focused-mcp-cancel"
	if _, err := f.store.Cancel(ctx, run.ID, run.Version, p, actor); !errors.Is(err, authz.ErrActionDenied) {
		t.Fatal("cancel bypassed start scope", err)
	}
	denied = ""
	t.Setenv("BILLIONMAIL_OKWHIP_W2_ENABLED", "false")
	if _, err := f.store.Get(ctx, run.ID, p); !errors.Is(err, ErrDisabled) {
		t.Fatal("focused read ignored live W2 disable", err)
	}
}

func TestFocusedPGFlagAndScopeChangesCancelInflightModelAndBlockCommit(t *testing.T) {
	for _, change := range []string{"w2_disabled", "w1_disabled", "scope_revoked"} {
		t.Run(change, func(t *testing.T) {
			f := focusedFixture(t)
			var allow atomic.Bool
			allow.Store(true)
			f.store.authorize = func(_ context.Context, _ authz.Principal, action authz.Action) error {
				if action == authz.WhatsAppAcquisitionStart && !allow.Load() {
					return authz.ErrActionDenied
				}
				return nil
			}
			entered, cancelled := make(chan struct{}), make(chan struct{})
			f.store.modelCall = func(ctx context.Context, _ modelConfig, _ modelRequest) (modelResponse, error) {
				close(entered)
				<-ctx.Done()
				close(cancelled)
				return modelResponse{}, ctx.Err()
			}
			input := f.input("research")
			input.TargetChannel = targetWhatsApp
			run, err := f.store.Start(context.Background(), input, f.p, f.actor("focused-live-start"))
			if err != nil {
				t.Fatal(err)
			}
			f.startRuntime(t)
			select {
			case <-entered:
			case <-time.After(3 * time.Second):
				t.Fatal("model not entered")
			}
			if change == "w2_disabled" {
				t.Setenv("BILLIONMAIL_OKWHIP_W2_ENABLED", "false")
			} else if change == "w1_disabled" {
				t.Setenv("BILLIONMAIL_OKWHIP_W1_ENABLED", "false")
			} else {
				allow.Store(false)
			}
			select {
			case <-cancelled:
			case <-time.After(3 * time.Second):
				t.Fatal("live focused change did not cancel external operation")
			}
			f.wait(t, run.ID, "failed")
			if f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_evidence`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_steps`) != 0 {
				t.Fatal("cancelled focused job committed evidence")
			}
		})
	}
}

func TestFocusedPGCommitHookRechecksFlagAndRollsBack(t *testing.T) {
	f := focusedFixture(t)
	input := f.input("research")
	input.TargetChannel = targetWhatsApp
	if _, err := f.store.Start(context.Background(), input, f.p, f.actor("focused-commit-start")); err != nil {
		t.Fatal(err)
	}
	j, err := f.store.claim(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("BILLIONMAIL_OKWHIP_W2_ENABLED", "false")
	e := sourcing.EvidenceInput{Field: "phone", Value: "+12025550100", Kind: "web_page", Label: "fact", SourceURL: "https://example.com/", Excerpt: "+12025550100", RetrievedAt: time.Now().Unix()}
	_, err = sourcing.NewStore(f.db).AddEvidence(context.Background(), f.company.Company.ID, f.company.Company.Version, e, f.store.stepActor(j, f.company.Company.ID, "focused-commit", e))
	if !errors.Is(err, ErrDisabled) || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_evidence`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_steps`) != 0 {
		t.Fatal("focused disable failed atomic commit guard", err)
	}
}
