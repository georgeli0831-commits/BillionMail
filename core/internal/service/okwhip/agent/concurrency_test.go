package agent

import (
	"context"
	"sync"
	"testing"
)

func TestUMConcurrentOwnerIssueReturnsSecretOnlyOnce(t *testing.T) {
	f := newAgentFixture(t)
	ctx := context.Background()
	input := IssueInput{ClientID: "codex-desktop", Scopes: []string{"suppression_check", "suppression_add"}, Confirm: true, IdempotencyKey: "fixture-concurrent-owner"}
	type result struct {
		issued IssuedToken
		err    error
	}
	results := make(chan result, 8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			issued, err := NewStore(f.db).Issue(ctx, f.owner, input)
			results <- result{issued, err}
		}()
	}
	wg.Wait()
	close(results)
	rawCount, createdCount := 0, 0
	var tokenID int64
	for result := range results {
		if result.err != nil {
			t.Fatal(result.err)
		}
		if tokenID == 0 {
			tokenID = result.issued.ID
		}
		if result.issued.ID != tokenID {
			t.Fatal("concurrent duplicate token")
		}
		if result.issued.Token != "" {
			rawCount++
		}
		if result.issued.Created {
			createdCount++
		}
	}
	if rawCount != 1 || createdCount != 1 || f.count(t, `SELECT COUNT(*) FROM account`) != 3 || f.count(t, `SELECT COUNT(*) FROM okwhip_agent_tokens`) != 1 || f.count(t, `SELECT COUNT(*) FROM okwhip_agent_owner_audit`) != 1 {
		t.Fatal("concurrent owner intent replay", rawCount, createdCount)
	}
}
