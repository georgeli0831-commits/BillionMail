package sourcing

import (
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func TestPostgresSuppressionAndLegacyOptOutNeverApprove(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	strategy := createStrategy(t, s, "strategy-blocked")
	if _, err := suppression.NewStore(s.DB).Add(ctx, suppression.Input{Kind: "domain", Value: "example.invalid", Reason: "Synthetic policy", Source: "test"}, suppression.Actor{ID: 1, IdempotencyKey: "suppressed-domain"}); err != nil {
		t.Fatal(err)
	}
	input := testImport()
	input.StrategyID = strategy.ID
	actor := testActor("import-blocked")
	actor.Source = "mcp_rows"
	preview, err := s.PreviewImport(ctx, input, actor)
	if err != nil || len(preview.SuppressedRows) != 1 || preview.SuppressedRows[0] != 2 {
		t.Fatalf("suppressed preview: %#v %v", preview, err)
	}
	result, err := s.CommitImport(ctx, input, actor)
	if err != nil {
		t.Fatal(err)
	}
	detail, err := s.GetCompany(ctx, result.CompanyIDs[0])
	if err != nil || !detail.Company.DomainSuppressed || detail.Company.Status != "review" || !detail.Contacts[0].Suppressed {
		t.Fatalf("suppression state: %#v %v", detail, err)
	}
	detail = contactCandidate(t, s, detail, detail.Contacts[0].Email, "verify-blocked")
	if _, err := s.Approve(ctx, detail.Company.ID, detail.Company.Version, detail.Contacts[0].ID, true, testActor("approve-blocked")); err == nil {
		t.Fatal("suppressed candidate approved")
	}
	if count(t, s.DB, "bm_contacts") != 0 || count(t, s.DB, "okwhip_sourcing_prospects") != 0 {
		t.Fatal("suppressed approval wrote contacts/prospects")
	}
	page, err := s.ListCompanies(ctx, strategy.ID, "review", "Synthetic", 50, 0)
	if err != nil || len(page.List) != 1 || !page.List[0].DomainSuppressed {
		t.Fatalf("suppression in list: %#v %v", page, err)
	}
	exec(t, s.DB, `DELETE FROM okwhip_suppressions`)
	inputCompany := testCompany("Synthetic IDN buyer")
	inputCompany.Domain = "xn--bcher-kva.example"
	idn, err := s.CreateCompany(ctx, strategy.ID, strategy.Version, inputCompany, testActor("candidate-idn"))
	if err != nil {
		t.Fatal(err)
	}
	idn = contactCandidate(t, s, idn, "seller@xn--bcher-kva.example", "contact-idn")
	exec(t, s.DB, `INSERT INTO bm_contacts(email,group_id,active,status) VALUES (' Seller@BÜCHER.Example ',1,0,1)`)
	if _, err := s.Approve(ctx, idn.Company.ID, idn.Company.Version, idn.Contacts[0].ID, true, testActor("idn-optout-approval")); !errors.Is(err, ErrApproval) {
		t.Fatalf("legacy case/IDN opt-out bypass: %v", err)
	}
	if count(t, s.DB, "bm_contacts") != 1 {
		t.Fatal("legacy opt-out got a new active alias")
	}
}

func TestPostgresConcurrentIdempotencyAndVersions(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	strategy := createStrategy(t, s, "strategy-concurrent")
	var group sync.WaitGroup
	results := make(chan CompanyDetail, 8)
	errorsC := make(chan error, 8)
	for index := 0; index < 8; index++ {
		group.Add(1)
		go func() {
			defer group.Done()
			detail, err := s.CreateCompany(ctx, strategy.ID, strategy.Version, testCompany("Synthetic concurrent"), testActor("same-company-intent"))
			results <- detail
			errorsC <- err
		}()
	}
	group.Wait()
	close(results)
	close(errorsC)
	for err := range errorsC {
		if err != nil {
			t.Fatal(err)
		}
	}
	var initial CompanyDetail
	for result := range results {
		if initial.Company.ID == 0 {
			initial = result
		}
		if result.Company.ID != initial.Company.ID {
			t.Fatal("idempotent race created different companies")
		}
	}
	if count(t, s.DB, "okwhip_sourcing_companies") != 1 {
		t.Fatal("duplicate company rows")
	}
	errorsC = make(chan error, 8)
	for index := 0; index < 8; index++ {
		group.Add(1)
		go func(index int) {
			defer group.Done()
			input := initial.Company.CompanyInput
			input.Name = fmt.Sprintf("Synthetic edit %d", index)
			_, err := s.UpdateCompany(ctx, initial.Company.ID, initial.Company.Version, input, testActor(fmt.Sprintf("concurrent-edit-%d", index)))
			errorsC <- err
		}(index)
	}
	group.Wait()
	close(errorsC)
	passed, conflicts := 0, 0
	for err := range errorsC {
		if err == nil {
			passed++
		} else if errors.Is(err, ErrConflict) {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	if passed != 1 || conflicts != 7 {
		t.Fatalf("lost update protection: %d successes %d conflicts", passed, conflicts)
	}
}

func TestPostgresSuppressionSerializesBeforeApproval(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	strategy := createStrategy(t, s, "strategy-lock-order")
	detail := createCandidate(t, s, strategy, "Synthetic locked", "candidate-lock-order")
	detail = contactCandidate(t, s, detail, "locked@synthetic.example.invalid", "contact-lock-order")
	locked, release := make(chan struct{}), make(chan struct{})
	policyDone := make(chan error, 1)
	go func() {
		policyDone <- s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
			// Same exclusive lock used by the U1 policy service.
			if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(?)`, int64(0x4f4b5755505531)); err != nil {
				return err
			}
			close(locked)
			<-release
			now := time.Now().Unix()
			_, err := tx.Exec(`INSERT INTO okwhip_suppressions(kind,value,reason,source,created_at,updated_at,created_by) VALUES ('email','locked@synthetic.example.invalid','Synthetic race','test',?,?,'test')`, now, now)
			return err
		})
	}()
	select {
	case <-locked:
	case err := <-policyDone:
		t.Fatal(err)
	case <-time.After(3 * time.Second):
		t.Fatal("policy lock timeout")
	}
	approveDone := make(chan error, 1)
	go func() {
		_, err := s.Approve(ctx, detail.Company.ID, detail.Company.Version, detail.Contacts[0].ID, true, testActor("approval-lock-order"))
		approveDone <- err
	}()
	select {
	case err := <-approveDone:
		close(release)
		<-policyDone
		t.Fatalf("approval passed policy lock early: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	if err := <-policyDone; err != nil {
		t.Fatal(err)
	}
	if err := <-approveDone; !suppression.IsSuppressed(err) {
		t.Fatalf("approval failed to see committed suppression: %v", err)
	}
	if count(t, s.DB, "bm_contacts") != 0 || count(t, s.DB, "okwhip_sourcing_prospects") != 0 {
		t.Fatal("suppression race wrote original contact/prospect")
	}
}
