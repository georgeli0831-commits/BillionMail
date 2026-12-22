package outreach

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"billionmail-core/internal/service/okwhip/outreachsmtp"
)

func TestAmandaSendIndexInput(t *testing.T) {
	for _, raw := range []string{"{}", " { \n\t } "} {
		if err := json.Unmarshal([]byte(raw), new(AmandaSendIndexInput)); err != nil {
			t.Fatal("empty object refused")
		}
	}
	for _, raw := range []string{"null", "[]", `{"recipients":[]}`, `{"email":"synthetic@example.invalid"}`, `{"actor":7}`} {
		if json.Unmarshal([]byte(raw), new(AmandaSendIndexInput)) == nil {
			t.Fatal("send index accepted unexpected input")
		}
	}
}

func TestAmandaSendIndexPostgres(t *testing.T) {
	db, exec, count := amandaFixture(t)
	ctx := context.Background()
	call := func(actor int64) (AmandaSendIndexData, error) {
		return AmandaSendIndex(ctx, db, actor, AmandaSendIndexInput{})
	}
	fail := func(actor int64, want error) {
		t.Helper()
		got, err := call(actor)
		if !errors.Is(err, want) || got.Salt != "" || got.Rows != nil {
			t.Fatal("unauthorized or oversized send index was not rejected atomically")
		}
	}
	fail(7, ErrPaused)
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	fail(8, ErrPaused)
	first, err := call(7)
	if err != nil || first.Rows == nil || len(first.Rows) != 0 || len(first.Salt) != 32 {
		t.Fatal("empty index unavailable")
	}

	exec(`INSERT INTO okwhip_outreach_deliveries(reference,email,company_domain,mailbox,scheduled_at,next_at,state,sent_at,evidence,actor)
    VALUES ('a','amanda@example.invalid','example.invalid',?,1,1,'accepted',400,'{}',7),
    ('b','unknown@example.invalid','example.invalid',?,2,2,'unknown',0,'{}',7),
    ('c','rejected@example.invalid','example.invalid',?,3,3,'rejected',0,'{}',7)`,
		outreachsmtp.AmandaEmail, outreachsmtp.AmandaEmail, outreachsmtp.AmandaEmail)
	exec(`INSERT INTO okwhip_mail_feedback(line,reference,kind,mailbox,stamp,actor) VALUES('outreach','a','hard_bounce',?,402,7)`, outreachsmtp.AmandaEmail)
	exec(`INSERT INTO recipient_info VALUES (1,20,'TEST+tag@Example.invalid',1,''),
      (2,20,'uncertain@example.invalid',1,''), (3,21,'legacy@example.invalid',1,'legacy'),
      (4,22,'skipped@example.invalid',3,'')`)
	exec(`INSERT INTO mailstat_message_ids VALUES ('s1','legacy'),('s2','legacy')`)
	exec(`INSERT INTO mailstat_send_mails VALUES ('s1',145000,'sent','legacy@example.invalid','2.0.0'),
       ('s2',200000,'sent','unrelated@example.invalid','2.0.0')`)
	exec(`INSERT INTO api_mail_logs VALUES (' test+TAG@example.invalid ',2,250),('failed@example.invalid',4,0),
       ('info@bücher.invalid',2,320),('info@xn--bcher-kva.invalid',2,330),('unknown@example.invalid',2,220)`)
	exec(`INSERT INTO okwhip_mail_https_dispatch(dispatch_key,message_id,state,provider_id,created_at,updated_at,payload)
      VALUES ('campaign:20:1','test1','accepted','p1',10,310,NULL),
      ('campaign:20:2','test2','unknown','',10,320,NULL),
      ('manual-test:one','test3','accepted','p2',10,340,convert_to('{"to":["Manual@example.invalid"],"html":"private-body"}','UTF8')),
      ('manual-test:batch_two','test4','sending','',10,350,convert_to('{"to":["batch@example.invalid"]}','UTF8')),
      ('manual-test:three','test5','rejected','',10,360,convert_to('{"to":["fail@example.invalid"]}','UTF8')),
      ('manual-test:four','test6','reserved','',10,370,NULL)`)

	type evidence struct {
		at      int64
		pending bool
	}
	want := map[string]evidence{
		"amanda@example.invalid": {400, false}, "unknown@example.invalid": {220, true},
		"test+tag@example.invalid": {310, false}, "uncertain@example.invalid": {0, true},
		"legacy@example.invalid": {145, true}, "info@xn--bcher-kva.invalid": {330, false},
		"manual@example.invalid": {340, false}, "batch@example.invalid": {0, true},
	}
	for i := 0; i < 2; i++ {
		data, err := call(7)
		if err != nil || data.Salt == first.Salt || len(data.Salt) != 32 || strings.ToLower(data.Salt) != data.Salt || len(data.Rows) != len(want) {
			t.Fatalf("invalid index result, rows=%d error=%v", len(data.Rows), err)
		}
		if _, err := hex.DecodeString(data.Salt); err != nil {
			t.Fatal("salt is not hexadecimal")
		}
		raw, err := json.Marshal(data)
		if err != nil || strings.ContainsAny(string(raw), "@") || strings.Contains(string(raw), "private-body") || strings.Contains(string(raw), ".invalid") {
			t.Fatal("private data in send index")
		}
		byKey := map[string]evidence{}
		for _, row := range data.Rows {
			key := sha256.Sum256([]byte(data.Salt + ":amanda@example.invalid"))
			if row.HardBounce != (row.Key == hex.EncodeToString(key[:])) {
				t.Fatal("hard bounce assigned to wrong recipient")
			}
			byKey[row.Key] = evidence{row.SentAt, row.Pending}
		}
		for email, expected := range want {
			sum := sha256.Sum256([]byte(data.Salt + ":" + email))
			if v, ok := byKey[hex.EncodeToString(sum[:])]; !ok || v != expected {
				t.Fatal("send index mismatch")
			}
		}
		first = data
	}
	count("okwhip_outreach_deliveries", 3)
	count("okwhip_mail_https_dispatch", 6)
	count("recipient_info", 4)
	count("okwhip_amanda_groups", 0)
	count("okwhip_amanda_messages", 0)
	fail(8, ErrPaused)

	exec(`INSERT INTO api_mail_logs SELECT 'synthetic-'||n||'@example.invalid',2,1 FROM generate_series(1,50001) AS n`)
	fail(7, ErrUnavailable)
}
