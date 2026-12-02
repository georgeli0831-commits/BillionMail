package bulkmail

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/gogf/gf/v2/container/gvar"
	"github.com/gogf/gf/v2/database/gdb"
)

type historyLookupDB struct {
	gdb.DB
	query func(context.Context, string, ...interface{}) (gdb.Result, error)
}

func (db historyLookupDB) GetAll(ctx context.Context, query string, args ...interface{}) (gdb.Result, error) {
	return db.query(ctx, query, args...)
}

func TestLookupHistoryUsesExactRecipientKeysAndLatestEvidence(t *testing.T) {
	const key = "sales+test@xn--bcher-kva.example"
	const unicodeKey = "sales+test@bücher.example"
	const pending = "pending@example.org"
	const absent = "absent@example.org"
	row := func(email, source string, sentAt int64, pending bool) gdb.Record {
		return gdb.Record{
			"recipient": gvar.New(email), "source": gvar.New(source),
			"last_sent_at": gvar.New(sentAt), "pending_or_unknown": gvar.New(pending),
		}
	}
	called := 0
	db := historyLookupDB{query: func(ctx context.Context, query string, args ...interface{}) (gdb.Result, error) {
		called++
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("history query must have a deadline")
		}
		wantArgs := []interface{}{key, unicodeKey, pending, absent}
		if !reflect.DeepEqual(args, wantArgs) || strings.Count(query, "?") != len(wantArgs) || strings.Contains(query, key) {
			t.Fatalf("history query did not bind the unique exact lookup keys: %v", args)
		}
		return gdb.Result{
			row(key, historyAPIMail, 120, false),
			row(unicodeKey, historyCampaignHTTPS, 130, true),
			row(pending, historyAPIMail, 0, true),
			row("sales@xn--bcher-kva.example", historyAPIMail, 200, false),
		}, nil
	}}
	got, err := LookupHistory(context.Background(), db, []string{key, key, pending, absent})
	want := map[string]History{
		key:     {PositiveSend: true, PendingOrUnknown: true, LastSentAt: 130, Source: historyCampaignHTTPS},
		pending: {PendingOrUnknown: true},
	}
	if err != nil || called != 1 || !reflect.DeepEqual(got, want) {
		t.Fatalf("history = %+v, query calls = %d, error = %v", got, called, err)
	}
}

func TestLookupHistoryRejectsInvalidInputsAndKeepsDriverErrorsPrivate(t *testing.T) {
	ctx := context.Background()
	if got, err := LookupHistory(ctx, nil, nil); err != nil || len(got) != 0 {
		t.Fatalf("empty history lookup = %+v, %v", got, err)
	}
	for _, input := range [][]string{{"Sales@example.org"}, {"not-an-address"}, make([]string, maxHistoryEmails+1)} {
		if _, err := LookupHistory(ctx, nil, input); err == nil {
			t.Fatal("history lookup accepted an invalid recipient list")
		}
	}
	db := historyLookupDB{query: func(context.Context, string, ...interface{}) (gdb.Result, error) {
		return nil, errors.New("driver logged address private@example.org")
	}}
	if got, err := LookupHistory(ctx, db, []string{"private@example.org"}); got != nil || err == nil || strings.Contains(err.Error(), "private@example.org") {
		t.Fatalf("history lookup should fail without returning a driver error: %+v, %v", got, err)
	}
}
