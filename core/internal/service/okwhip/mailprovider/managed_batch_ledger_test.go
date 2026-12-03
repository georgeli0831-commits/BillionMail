package mailprovider

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/gogf/gf/v2/database/gdb"
)

func TestManagedBatchLedgerKeepsEachInboxPrivateAndIdempotent(t *testing.T) {
	db, capture := ledgerFixture(t)
	ctx := context.Background()
	var mails []Mail
	for _, email := range []string{"first@example.invalid", "second@example.invalid", "third@example.invalid"} {
		mail := good()
		mail.IdempotencyKey = ""
		mail.To = []string{email}
		mail.DispatchKey = TestBatchDispatchPrefix + email[:2]
		messageID, err := ReserveMessageID(ctx, db, mail.DispatchKey, func() string { return "<" + email + ">" })
		if err != nil {
			t.Fatal(err)
		}
		mail.MessageID = messageID
		if _, err := Deliver(ctx, mail); !errors.Is(err, ErrMessage) {
			t.Fatalf("unprotected test batch has no suppression guard: %v", err)
		}
		mail.BeforeDispatch = func(context.Context, gdb.TX) error { return nil }
		result, err := Deliver(ctx, mail)
		if err != nil || result.Replayed || result.ID == "" {
			t.Fatalf("synthetic local provider acceptance: %+v, %v", result, err)
		}
		mails = append(mails, mail)
	}
	for _, mail := range mails {
		if result, err := Deliver(ctx, mail); err != nil || !result.Replayed {
			t.Fatalf("recorded acceptance must be replayed without a provider request: %+v, %v", result, err)
		}
	}
	if len(capture.bodies) != len(mails) || len(capture.keys) != len(mails) {
		t.Fatalf("wanted exactly three separate provider calls, got %d", len(capture.keys))
	}
	for index, body := range capture.bodies {
		var request request
		if err := json.Unmarshal([]byte(body), &request); err != nil || !slices.Equal(request.To, mails[index].To) {
			t.Fatalf("provider request %d shared other test inboxes or had invalid JSON", index+1)
		}
	}
	blocked := errors.New("synthetic suppression guard refusal")
	mail := mails[0]
	mail.BeforeDispatch = func(context.Context, gdb.TX) error { return blocked }
	if _, err := Deliver(ctx, mail); !errors.Is(err, blocked) || len(capture.keys) != 3 {
		t.Fatal("current inhibition was not checked even when there was an earlier acceptance")
	}
}
