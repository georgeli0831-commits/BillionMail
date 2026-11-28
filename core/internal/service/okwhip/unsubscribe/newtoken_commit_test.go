package unsubscribe

import (
	"context"
	"testing"

	"github.com/gogf/gf/v2/database/gdb"
)

func TestU2DeferredCommitFailureReturnsNoResultAndRollsBackEveryWrite(t *testing.T) {
	for _, mode := range []string{"token", "manual"} {
		t.Run(mode, func(t *testing.T) {
			s := fixture(t)
			link := issue(t, s)
			contactMutation(t, s)
			exec(t, s.DB, `CREATE FUNCTION reject_u2_commit() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN RAISE EXCEPTION 'synthetic deferred commit failure'; END $$`)
			exec(t, s.DB, `CREATE CONSTRAINT TRIGGER reject_u2_commit
 AFTER INSERT ON okwhip_unsubscribe_audit DEFERRABLE INITIALLY DEFERRED
 FOR EACH ROW EXECUTE FUNCTION reject_u2_commit()`)
			ctx := context.Background()
			callbackRan := false
			mutation := func(ctx context.Context, tx gdb.TX, ref Reference) error {
				if _, err := tx.Ctx(ctx).Exec(`UPDATE synthetic_contacts SET active=0
 WHERE recipient=? AND (group_id=? OR ?=0)`, ref.Recipient, ref.GroupID, ref.GroupID); err != nil {
					return err
				}
				// Both inserts and the group update are visible before COMMIT:
				// an immediate statement error would never reach this callback.
				row, err := tx.Ctx(ctx).GetOne(`SELECT
 (SELECT COUNT(*) FROM okwhip_suppressions) AS policies,
 (SELECT COUNT(*) FROM okwhip_unsubscribe_audit) AS audits,
 (SELECT COUNT(*) FROM synthetic_contacts WHERE active=0) AS inactive`)
				if err != nil {
					return err
				}
				if row["policies"].Int() != 1 || row["audits"].Int() != 1 || row["inactive"].Int() == 0 {
					t.Fatalf("writes were absent before deferred constraint: %v", row)
				}
				callbackRan = true
				return nil
			}
			invoke := func() (Result, error) {
				if mode == "token" {
					return s.Consume(ctx, link.Token, mutation)
				}
				return s.Manual(ctx, " Synthetic@Example.Invalid ", "198.51.100.7:4321", mutation)
			}
			result, err := invoke()
			if !callbackRan || !IsUnavailable(err) || result != (Result{}) {
				t.Fatalf("COMMIT failure returned successful/partial result: callback=%t result=%+v err=%v", callbackRan, result, err)
			}
			if count(t, s, "okwhip_suppressions") != 0 || count(t, s, "okwhip_unsubscribe_audit") != 0 || count(t, s, "okwhip_unsubscribe_limits") != 0 {
				t.Fatal("COMMIT failure retained policy, audit or manual quota writes")
			}
			row, err := s.DB.GetOne(ctx, `SELECT SUM(active) AS active FROM synthetic_contacts`)
			if err != nil || row["active"].Int() != 2 {
				t.Fatal("COMMIT failure retained group mutation", row, err)
			}
			exec(t, s.DB, `DROP TRIGGER reject_u2_commit ON okwhip_unsubscribe_audit`)
			result, err = invoke()
			if err != nil || result.Entry.ID == 0 || result.Existing || count(t, s, "okwhip_suppressions") != 1 || count(t, s, "okwhip_unsubscribe_audit") != 1 {
				t.Fatal("same request could not retry after COMMIT failure", result, err)
			}
			row, err = s.DB.GetOne(ctx, `SELECT SUM(active) AS active FROM synthetic_contacts`)
			wantActive := 0
			if mode == "token" {
				wantActive = 1
			}
			if err != nil || row["active"].Int() != wantActive {
				t.Fatal("successful retry lost exact group mutation", row, err)
			}
		})
	}
}
