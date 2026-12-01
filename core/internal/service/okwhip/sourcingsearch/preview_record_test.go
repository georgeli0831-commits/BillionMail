package sourcingsearch

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestPostgresRecordedPreviewNeverPersistsProviderResults(t *testing.T) {
	s, _, _ := fixture(t)
	calls := 0
	preview := func(context.Context, LocalProviderQuery) (LocalSearchPreview, error) {
		calls++
		return LocalSearchPreview{Provider: "brave", Ephemeral: true, RequestsUsed: 1, ProviderStatus: "completed", Results: []LocalSearchResult{{URL: "https://provider-secret-payload.invalid/contact", Title: "synthetic-provider-secret-title", Description: "synthetic-provider-secret-snippet", Contacts: []LocalSearchContact{{Channel: "email", Value: "private-result@provider-secret-payload.invalid"}}}}}, nil
	}
	input := LocalProviderQuery{Provider: "brave", Query: "synthetic bakery distributors", Count: 1, ContactChannel: "email"}
	r, err := RecordPreview(context.Background(), s.DB, "ui:1:synthetic-preview-001", input, preview)
	if err != nil || r.BatchName == "" || len(r.Results) != 1 {
		t.Fatalf("preview: %#v %v", r, err)
	}
	if _, err := RecordPreview(context.Background(), s.DB, "ui:1:synthetic-preview-001", input, preview); !errors.Is(err, ErrPreviewAttempted) || calls != 1 {
		t.Fatal("paid I/O retried", err, calls)
	}
	rows, err := s.DB.GetAll(context.Background(), `SELECT row_to_json(b)::text AS body FROM okwhip_customer_batches b`)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		body := row["body"].String()
		for _, secret := range []string{"provider-secret-payload", "synthetic-provider-secret-title", "synthetic-provider-secret-snippet", "private-result@"} {
			if strings.Contains(body, secret) {
				t.Fatal("provider result persisted")
			}
		}
	}
	n, err := s.DB.GetCount(context.Background(), `SELECT COUNT(*) FROM okwhip_sourcing_companies`)
	if err != nil || n != 0 {
		t.Fatal("preview created customer")
	}
}
