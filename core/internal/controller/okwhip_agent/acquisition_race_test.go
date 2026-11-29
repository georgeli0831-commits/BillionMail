package okwhip_agent_test

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/whatsapp"
	"billionmail-core/internal/service/okwhip/whatsapptransfer"
	"context"
	"errors"
	"github.com/gogf/gf/v2/database/gdb"
	"testing"
	"time"
)

func TestW2ConcurrentBlockCannotBeBypassedByNewReference(t *testing.T) {
	f, p, _, company := acquisitionFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	actor := sourcing.Actor{ID: p.AccountID, Label: "ui:synthetic", Source: "ui", Owner: true, IdempotencyKey: "w2-existing-phone"}
	original, err := whatsapp.NewStore(f.db).CreateIdentity(ctx, whatsapp.IdentityInput{CompanyID: company.Company.ID, AccountRef: "original-manual", UserID: "original", Phone: "+12025550100", DisplayName: "Synthetic"}, actor)
	if err != nil {
		t.Fatal(err)
	}
	held, release := make(chan struct{}), make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	actor.IdempotencyKey = "w2-concurrent-block"
	actor.AfterTx = func(context.Context, gdb.TX, any) error {
		close(held)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	blocked := make(chan error, 1)
	go func() {
		_, err := whatsapp.NewStore(f.db).Block(ctx, original.Identity.ID, 1, "Synthetic exit", actor)
		blocked <- err
	}()
	select {
	case <-held:
	case <-ctx.Done():
		t.Fatal("block did not reach locked transaction")
	}
	transferActor := sourcing.Actor{ID: p.AccountID, Label: "ui:synthetic", Source: "ui", Owner: true, IdempotencyKey: "w2-concurrent-transfer"}
	in := whatsapptransfer.Input{CompanyID: company.Company.ID, CompanyVersion: company.Company.Version, ContactKind: "whatsapp_url", Canonical: "https://wa.me/12025550100", AccountRef: "different-account", UserID: "new-reference", DisplayName: "Synthetic"}
	transferred := make(chan error, 1)
	go func() { _, err := whatsapptransfer.NewStore(f.db).Transfer(ctx, in, transferActor); transferred <- err }()
	waiter := false
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		n, err := f.db.GetCount(ctx, `SELECT COUNT(*) FROM pg_locks WHERE locktype='advisory' AND NOT granted AND objid=?`, int64(0x57315741))
		if err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			waiter = true
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !waiter {
		t.Fatal("transfer did not wait for W1 workspace lock")
	}
	close(release)
	if err := <-blocked; err != nil {
		t.Fatal(err)
	}
	if err := <-transferred; !errors.Is(err, whatsapp.ErrBlocked) {
		t.Fatal("concurrent block bypassed", err)
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_whatsapp_identities`) != 1 || f.count(t, `SELECT COUNT(*) FROM okwhip_whatsapp_acquisition_transfers`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_whatsapp_audit`) != 2 {
		t.Fatal("blocked transfer partially committed")
	}
}
func TestW2TransferIdempotencyDoesNotReuseW1Namespace(t *testing.T) {
	f, p, _, company := acquisitionFixture(t)
	ctx := context.Background()
	actor := sourcing.Actor{ID: p.AccountID, Label: "ui:synthetic", Source: "ui", Owner: true, IdempotencyKey: "same-user-selected-key"}
	_, err := whatsapp.NewStore(f.db).CreateIdentity(ctx, whatsapp.IdentityInput{CompanyID: company.Company.ID, AccountRef: "manual", UserID: "unrelated", DisplayName: "Other manual reference"}, actor)
	if err != nil {
		t.Fatal(err)
	}
	in := whatsapptransfer.Input{CompanyID: company.Company.ID, CompanyVersion: company.Company.Version, ContactKind: "whatsapp_url", Canonical: "https://wa.me/12025550100", AccountRef: "manual", UserID: "transferred", DisplayName: "Synthetic buyer"}
	result, err := whatsapptransfer.NewStore(f.db).Transfer(ctx, in, actor)
	if err != nil || result.Identity.Phone != "+12025550100" || result.Identity.UserID != "transferred" {
		t.Fatal("W1 audit key interfered with transfer", err)
	}
}
