package mailhealth

import (
	"context"
	"errors"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/outreachpolicy"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"billionmail-core/internal/service/okwhip/suppression"
	"github.com/gogf/gf/v2/database/gdb"
)

func TestDailyOptOutBoundary(t *testing.T) {
	for _, tc := range []struct {
		amanda          bool
		opted, accepted int
		want            string
	}{
		{true, 1, 0, ""}, {true, 1, 1, amandaOptOutPause}, {true, 1, 2, ""},
		{true, 2, 3, amandaOptOutPause}, {true, 49, 100, ""}, {true, 50, 100, ""},
		{true, 51, 100, amandaOptOutPause}, {true, 50, 99, amandaOptOutPause},
		{false, 1, 0, optOutPause}, {false, 3, 100, ""}, {false, 4, 100, optOutPause},
	} {
		if got := dailyOptOutReason(tc.amanda, tc.opted, tc.accepted); got != tc.want {
			t.Errorf("%+v got %q", tc, got)
		}
	}
}

func TestAmandaDailyOptOutPostgres(t *testing.T) {
	ctx := context.Background()
	db, exec := healthFixture(t)
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	t.Setenv(outreachsmtp.AliEnabledEnv, "true")
	t.Setenv(outreachsmtp.EnabledEnv, "")
	t.Setenv("BILLIONMAIL_OKWHIP_U2_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_U2_PUBLIC_ORIGIN", "https://console.okwhipwholesale.com")
	t.Setenv("OKWHIP_AB_TEST_RECIPIENTS", "")
	const email = outreachsmtp.AmandaEmail
	if _, err := Save(ctx, db, 1, Mailbox{Provider: outreachsmtp.ProviderAliyun, Email: email, Name: "Amanda",
		Limits: outreachpolicy.DefaultLimits(), Password: "fixtureOnly12345"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	exec(`INSERT INTO okwhip_outreach_deliveries(reference,email,company_domain,mailbox,scheduled_at,next_at,state,sent_at,evidence,actor)
 SELECT 'a'||i,'buyer'||i||'@example.invalid','example.invalid',?,?,?,'accepted',?,'{}',1 FROM generate_series(1,100) i`,
		email, now, now, now)
	record := func(ref, kind string) {
		t.Helper()
		if _, err := Record(ctx, db, 1, Event{Line: Outreach, Reference: ref, Kind: kind}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(reason string) ResumeInput {
		t.Helper()
		status, err := Inspect(ctx, db, 1, struct{}{})
		if err != nil {
			t.Fatal(err)
		}
		err = db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
			return CheckOutreach(ctx, tx, email)
		})
		if reason == "" && err != nil || reason != "" && !errors.Is(err, ErrHeld) {
			t.Fatalf("expected %q, got %v", reason, err)
		}
		for _, r := range status.Rows {
			if r.Line == Outreach && r.Mailbox == "" {
				if r.Paused != reason || (r.PauseVersion == "") != (reason == "") {
					t.Fatalf("expected %q, got %+v", reason, r)
				}
				return ResumeInput{Outreach, "", r.Paused, r.PauseVersion}
			}
		}
		t.Fatal("outreach row missing")
		return ResumeInput{}
	}
	exec(`INSERT INTO okwhip_mail_feedback(line,reference,kind,mailbox,stamp,actor)
 SELECT 'outreach','a'||i,'unsubscribe',?,?,1 FROM generate_series(1,49) i`, email, now)
	check("")
	record("a50", "unsubscribe")
	check("")
	// A second source for the same withdrawal cannot push 50/100 over the line.
	exec(`INSERT INTO okwhip_unsubscribe_tokens(id,token_hash,recipient,group_id,task_id,item_id,provenance,issued_at,expires_at,created_at,updated_at)
 SELECT 1,'synthetic',email,1,id,id,'outreach',1,2,1,1 FROM okwhip_outreach_deliveries WHERE reference='a50'`)
	exec(`INSERT INTO okwhip_unsubscribe_audit(suppression_id,actor,source,token_id,task_id,item_id,created_at,updated_at)
 SELECT 100,'public','u2_token',1,task_id,item_id,?,? FROM okwhip_unsubscribe_tokens`, now, now)
	check("")
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "")
	check(optOutPause)
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	check("")
	record("a51", "unsubscribe")
	first := check("今日退订率超过 50%")
	record("a52", "unsubscribe")
	if _, err := Resume(ctx, db, 1, first); !errors.Is(err, ErrInvalid) {
		t.Fatal("stale resume accepted")
	}
	if _, err := Resume(ctx, db, 1, check(amandaOptOutPause)); err != nil {
		t.Fatal(err)
	}
	check("")
	if !suppression.IsSuppressed(suppression.Check(ctx, db, "buyer50@example.invalid")) {
		t.Fatal("individual opt-out was lost")
	}
	record("a53", "unsubscribe")
	check(amandaOptOutPause)
	// Previously acknowledged withdrawals stay acknowledged across an upgrade.
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "")
	if _, err := Resume(ctx, db, 1, check(optOutPause)); err != nil {
		t.Fatal(err)
	}
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	check("")
	record("a55", "unsubscribe")
	check(amandaOptOutPause)
	record("a54", "complaint")
	check(complaintPause)

	// A configured Amanda identity must not relax Resend's separate gate.
	exec(`INSERT INTO okwhip_bulk_campaigns VALUES(1,101,1,?,'test','test',50,'{"sender":{"email":"demo@example.invalid"}}')`, now)
	exec(`INSERT INTO okwhip_bulk_campaign_recipients SELECT 'client'||i||'@example.invalid',101,i FROM generate_series(1,50) i`)
	exec(`INSERT INTO okwhip_mail_https_dispatch(dispatch_key,message_id,state,provider_id,created_at,updated_at)
 SELECT 'campaign:101:'||i,'fixture','accepted','r'||i,?,? FROM generate_series(1,50) i`, now, now)
	exec(`INSERT INTO okwhip_mail_feedback(line,reference,kind,mailbox,stamp,actor)
 SELECT 'resend','r'||i,'unsubscribe','demo@example.invalid',?,1 FROM generate_series(1,2) i`, now)
	if err := db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		return CheckResend(ctx, tx, "demo@example.invalid")
	}); !errors.Is(err, ErrHeld) {
		t.Fatalf("expected Resend pause at 4%%, got %v", err)
	}
}
