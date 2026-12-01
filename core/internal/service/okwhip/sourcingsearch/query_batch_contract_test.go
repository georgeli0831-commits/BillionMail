package sourcingsearch

import (
	"context"
	"strings"
	"testing"
)

func TestPostgresBatchQueryContractAccepts600RunesWithoutTruncation(t *testing.T) {
	s, _, _ := fixture(t)
	ctx := context.Background()
	query := strings.Repeat("供", 600)
	calls := 0
	preview := func(_ context.Context, in LocalProviderQuery) (LocalSearchPreview, error) {
		calls++
		if in.Query != query {
			t.Fatal("query truncated")
		}
		return LocalSearchPreview{Provider: "brave", Ephemeral: true, RequestsUsed: 1}, nil
	}
	if _, err := RecordPreview(ctx, s.DB, "query-600-runes", LocalProviderQuery{Provider: "brave", Query: query, Count: 1}, preview); err != nil || calls != 1 {
		t.Fatal("600-rune preview blocked", err, calls)
	}
	if _, err := RecordPreview(ctx, s.DB, "query-601-runes", LocalProviderQuery{Provider: "brave", Query: query + "供", Count: 1}, preview); err == nil || calls != 1 {
		t.Fatal("601-rune query accepted", err, calls)
	}
}

func TestPostgresPersistentDiscoveryKeeps600CharacterQuery(t *testing.T) {
	f := newDiscoveryFixture(t)
	in := f.input()
	in.Query = strings.Repeat("s", 600)
	r, err := f.store.discover(context.Background(), in, f.p, actor("persistent-query-600"), f.deps)
	if err != nil || r.Input.Query != in.Query {
		t.Fatal("persistent query contract changed", err)
	}
	row, err := f.store.DB.GetOne(context.Background(), `SELECT parameters->>'query' AS query FROM okwhip_customer_batches WHERE origin_kind='discovery' AND origin_id=?`, r.ID)
	if err != nil || row["query"].String() != in.Query {
		t.Fatal("persistent metadata truncated", err)
	}
}
