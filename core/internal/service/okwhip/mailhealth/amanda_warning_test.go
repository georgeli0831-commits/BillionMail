package mailhealth

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/outreachpolicy"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"billionmail-core/internal/service/okwhip/suppression"
	"github.com/gogf/gf/v2/database/gdb"
)

func TestAmandaWarningIdentity(t *testing.T) {
	const email = outreachsmtp.AmandaEmail
	for _, tc := range []struct {
		box  Box
		want bool
	}{
		{Box{Provider: outreachsmtp.ProviderAliyun, Name: "Amanda", Email: email}, true},
		{Box{Provider: outreachsmtp.ProviderGmail, Name: "Amanda", Email: email}, false},
		{Box{Provider: outreachsmtp.ProviderAliyun, Name: "Amanda", Email: "other@okwhiptrade.com"}, false},
		{Box{Provider: outreachsmtp.ProviderAliyun, Name: "Other", Email: email}, false},
		{Box{Provider: outreachsmtp.ProviderAliyun, Name: "Amanda", Email: email, Active: true}, false},
	} {
		if tc.box.isAmandaAliyun() != tc.want {
			t.Fatalf("wrong warning policy for %+v", tc.box)
		}
	}
}

func TestAmandaBounceWarningPostgres(t *testing.T) {
	ctx := context.Background()
	db, exec := healthFixture(t)
	const email = outreachsmtp.AmandaEmail
	if _, err := Save(ctx, db, 1, Mailbox{Provider: outreachsmtp.ProviderAliyun, Email: email, Name: "Amanda",
		Limits: outreachpolicy.DefaultLimits(), Password: "fixtureOnly12345"}); err != nil {
		t.Fatal(err)
	}
	yesterday := time.Now().UTC().Truncate(24*time.Hour).Unix() - 120
	exec(`INSERT INTO okwhip_outreach_deliveries(reference,email,company_domain,mailbox,scheduled_at,next_at,state,sent_at,evidence,actor)
 SELECT 'a'||i,'buyer'||i||'@example.invalid','example.invalid',?,?+i,?+i,'accepted',?+i,'{}',1 FROM generate_series(1,49) i`,
		email, yesterday, yesterday, yesterday)
	record := func(ref, kind string) {
		t.Helper()
		if _, err := Record(ctx, db, 1, Event{Line: Outreach, Reference: ref, Kind: kind}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(warning, paused, linePaused string) {
		t.Helper()
		status, err := Inspect(ctx, db, 1, struct{}{})
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, r := range status.Rows {
			if r.Line == Outreach && r.Mailbox == "" && r.Paused != linePaused {
				t.Fatalf("unexpected outreach pause: %+v", r)
			}
			if r.Line != Outreach || r.Mailbox != email {
				if r.BounceWarning != "" {
					t.Fatalf("warning leaked to another row: %+v", r)
				}
				continue
			}
			found = true
			if r.Paused != paused || r.PauseVersion != "" || !strings.Contains(r.BounceWarning, warning) ||
				(warning != "" && !strings.Contains(r.BounceWarning, "超过 2%")) {
				t.Fatalf("unexpected Amanda health: %+v", r)
			}
			raw, err := json.Marshal(r)
			if err != nil || strings.Contains(string(raw), `"bounce_warning"`) != (warning != "") {
				t.Fatalf("wrong warning visibility: %s (%v)", raw, err)
			}
		}
		if !found {
			t.Fatal("missing Amanda row")
		}
		err = db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
			return CheckOutreach(ctx, tx, email)
		})
		held := paused != "" || linePaused != ""
		if held && !errors.Is(err, ErrHeld) || !held && err != nil {
			t.Fatalf("expected hold=%t, got %v", held, err)
		}
	}
	record("a2", "soft_bounce")
	check("", "", "")
	record("a1", "hard_bounce")
	const firstNotice = "最近 49 封中有 1 封硬退信"
	check(firstNotice, "", "")
	if _, err := Resume(ctx, db, 1, ResumeInput{Outreach, email, bouncePause, "2.0"}); !errors.Is(err, ErrInvalid) {
		t.Fatal("warning accepted a resume action")
	}
	// A historical acknowledgement must neither hide nor be rewritten by a notice.
	exec(`INSERT INTO okwhip_mail_resumes(line,mailbox,reason,actor,stamp,feedback_id,audit_id)
 SELECT line,mailbox,?,1,stamp,id,0 FROM okwhip_mail_feedback WHERE reference='a1'`, bouncePause)
	check(firstNotice, "", "")
	exec(`UPDATE okwhip_mail_feedback SET stamp=? WHERE reference='a1'`, yesterday+60)
	check(firstNotice, "", "")

	// Explicit SMTP address rejections count alongside accepted deliveries.
	exec(`INSERT INTO okwhip_outreach_deliveries(reference,email,company_domain,mailbox,scheduled_at,next_at,state,evidence,actor)
 VALUES('a50','missing@example.invalid','example.invalid',?,?,?,'rejected','{}',1)`, email, yesterday+70, yesterday+70)
	exec(`INSERT INTO okwhip_mail_feedback(line,reference,kind,mailbox,stamp,actor)
 VALUES('outreach','a50','hard_bounce',?,?,0)`, email, yesterday+70)
	const notice = "最近 50 封中有 2 封硬退信"
	check(notice, "", "")
	exec(`INSERT INTO okwhip_outreach_deliveries(reference,email,company_domain,mailbox,scheduled_at,next_at,state,sent_at,evidence,actor)
 VALUES('a51','new@example.invalid','example.invalid',?,?,?,'accepted',?,'{}',1)`, email, yesterday+71, yesterday+71, yesterday+71)
	check("", "", "") // a1 aged out, exactly 2% remains.
	if !suppression.IsSuppressed(suppression.Check(ctx, db, "buyer1@example.invalid")) {
		t.Fatal("rolling window cleared recipient suppression")
	}
	record("a51", "hard_bounce")
	check(notice, "", "")
	record("a3", "unsubscribe")
	check(notice, "", optOutPause)
	record("a4", "complaint")
	check(notice, "", complaintPause)
	exec(`INSERT INTO okwhip_mail_feedback(line,reference,kind,mailbox,stamp,actor)
 VALUES('outreach','auth','auth_failed',?,?,0)`, email, yesterday+80)
	check(notice, authPause, complaintPause)
}
