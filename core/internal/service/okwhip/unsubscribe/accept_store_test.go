package unsubscribe

import (
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func contactMutation(t *testing.T, s *Store) Mutation {
	t.Helper()
	exec(t, s.DB, `CREATE TABLE synthetic_contacts(id BIGINT PRIMARY KEY,recipient TEXT,group_id BIGINT,active INTEGER)`)
	exec(t, s.DB, `INSERT INTO synthetic_contacts VALUES(1,' Synthetic@Example.Invalid ',7,1),(2,' Synthetic@Example.Invalid ',8,1)`)
	return func(ctx context.Context, tx gdb.TX, ref Reference) error {
		_, err := tx.Ctx(ctx).Exec(`UPDATE synthetic_contacts SET active=0 WHERE recipient=? AND group_id=?`, ref.Recipient, ref.GroupID)
		return err
	}
}

func TestU2AtomicDuplicateAndRemoveReaddWithAllFlagsOff(t *testing.T) {
	s := fixture(t)
	link := issue(t, s)
	mutate := contactMutation(t, s)
	ctx := context.Background()
	for _, env := range []string{"BILLIONMAIL_OKWHIP_U2_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
		t.Setenv(env, "false")
	}
	first, err := s.Consume(ctx, link.Token, mutate)
	if err != nil || first.Existing || first.Entry.Value != "synthetic@example.invalid" || first.Entry.CreatedBy != "public" {
		t.Fatal(first, err)
	}
	second, err := s.Consume(ctx, link.Token, mutate)
	if err != nil || !second.Existing || second.Entry != first.Entry || count(t, s, "okwhip_unsubscribe_audit") != 1 || count(t, s, "okwhip_suppression_audit") != 0 {
		t.Fatal("duplicate changed first source/audit", second, err)
	}
	row, err := s.DB.GetOne(ctx, `SELECT SUM(active) AS active FROM synthetic_contacts`)
	if err != nil || row["active"].Int() != 1 {
		t.Fatal("opted out wrong group", row, err)
	}
	audit, err := s.DB.GetOne(ctx, `SELECT actor,source FROM okwhip_unsubscribe_audit`)
	if err != nil || audit["actor"].String() != "public" || audit["source"].String() != "u2_token" {
		t.Fatal("public impersonated admin", audit, err)
	}
	// Removal must retain history. Old, still valid tokens can start a new active generation.
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	if _, err := suppression.NewStore(s.DB).Remove(ctx, first.Entry.ID, true, suppression.Actor{ID: 1, IdempotencyKey: "u2-owner-removal"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "false")
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "false")
	third, err := s.Consume(ctx, link.Token, mutate)
	if err != nil || third.Existing || third.Entry.ID == first.Entry.ID || count(t, s, "okwhip_unsubscribe_audit") != 2 {
		t.Fatal("old valid token stayed consumed", third, err)
	}
}

func TestU2PreservesExistingFirstProvenance(t *testing.T) {
	s := fixture(t)
	link := issue(t, s)
	ctx := context.Background()
	first, err := suppression.NewStore(s.DB).Add(ctx, suppression.Input{Kind: "email", Value: "synthetic@example.invalid", Reason: "owner request", Source: "admin"}, suppression.Actor{ID: 1, IdempotencyKey: "u2-existing-admin"})
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.Consume(ctx, link.Token, nil)
	if err != nil || !result.Existing || result.Entry != first || count(t, s, "okwhip_unsubscribe_audit") != 1 {
		t.Fatal("public request replaced existing provenance", result, err)
	}
}

func TestU2MutationOrAuditFailureRollsBackPolicyAndContact(t *testing.T) {
	s := fixture(t)
	link := issue(t, s)
	mutate := contactMutation(t, s)
	ctx := context.Background()
	if _, err := s.Consume(ctx, link.Token, func(ctx context.Context, tx gdb.TX, ref Reference) error {
		if err := mutate(ctx, tx, ref); err != nil {
			return err
		}
		return errors.New("synthetic BM2 failure")
	}); !IsUnavailable(err) {
		t.Fatal("mutation failed without retryable failure", err)
	}
	if count(t, s, "okwhip_suppressions") != 0 || count(t, s, "okwhip_unsubscribe_audit") != 0 {
		t.Fatal("mutation failure partially committed")
	}
	row, err := s.DB.GetOne(ctx, `SELECT SUM(active) AS active FROM synthetic_contacts`)
	if err != nil || row["active"].Int() != 2 {
		t.Fatal("contact failure partially committed", row, err)
	}
	exec(t, s.DB, `CREATE FUNCTION reject_u2_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic public audit failure'; END $$`)
	exec(t, s.DB, `CREATE TRIGGER reject_u2_audit BEFORE INSERT ON okwhip_unsubscribe_audit FOR EACH ROW EXECUTE FUNCTION reject_u2_audit()`)
	if _, err := s.Consume(ctx, link.Token, mutate); !IsUnavailable(err) {
		t.Fatal("audit error faked success", err)
	}
	if count(t, s, "okwhip_suppressions") != 0 {
		t.Fatal("audit failure leaked policy")
	}
}

func TestU2ConcurrentRequestsDedupeCurrentGenerationAndHonorDeadline(t *testing.T) {
	s := fixture(t)
	link := issue(t, s)
	ctx := context.Background()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.Consume(ctx, link.Token, nil); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if count(t, s, "okwhip_suppressions") != 1 || count(t, s, "okwhip_unsubscribe_audit") != 1 {
		t.Fatal("concurrency duplicated active generation")
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := suppression.AcquirePublicOptOutTx(ctx, tx); err != nil {
		t.Fatal(err)
	}
	short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if _, err := s.Manual(short, "deadline@example.invalid", "198.51.100.7:1234", nil); !IsUnavailable(err) {
		t.Fatal("gate wait ignored context", err)
	}
	if count(t, s, "okwhip_suppressions") != 1 {
		t.Fatal("cancelled request wrote policy")
	}
}

func TestU2MissingPolicyOrAuditNeverCreatesStorageOrFakesSuccess(t *testing.T) {
	for _, table := range []string{"okwhip_suppressions", "okwhip_unsubscribe_audit"} {
		t.Run(table, func(t *testing.T) {
			s := fixture(t)
			link := issue(t, s)
			exec(t, s.DB, "DROP TABLE "+table)
			if _, err := s.Consume(context.Background(), link.Token, nil); !IsUnavailable(err) {
				t.Fatal("missing storage faked success", err)
			}
			if _, err := s.Manual(context.Background(), "manual@example.invalid", "198.51.100.8:1234", nil); !IsUnavailable(err) {
				t.Fatal("manual storage faked success", err)
			}
			row, err := s.DB.GetOne(context.Background(), `SELECT to_regclass(?) AS storage`, table)
			if err != nil || row["storage"].String() != "" {
				t.Fatal("consumer created missing storage", row, err)
			}
			if table != "okwhip_suppressions" && count(t, s, "okwhip_suppressions") != 0 {
				t.Fatal("missing audit leaked policy")
			}
		})
	}
}
