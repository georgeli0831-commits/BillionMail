package outreach

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"github.com/gogf/gf/v2/container/gvar"
	"github.com/gogf/gf/v2/database/gdb"
)

func amandaCompanyFor(t *testing.T, rows []amandaCompanyRow, salt, email string) amandaCompanyRow {
	t.Helper()
	sum := sha256.Sum256([]byte(salt + ":" + email))
	for _, row := range rows {
		if row.Key == hex.EncodeToString(sum[:]) {
			return row
		}
	}
	t.Fatal("missing synthetic match")
	return amandaCompanyRow{}
}

func TestAmandaCompanyAliases(t *testing.T) {
	const salt = "fixture"
	record := func(email string, id, owner int64) gdb.Record {
		return gdb.Record{"email": gvar.New(email), "company_id": gvar.New(id), "owner_group": gvar.New(owner), "owner_version": gvar.New(2)}
	}
	rows := gdb.Result{record("a@bücher.invalid", 1, 4), record("A@xn--bcher-kva.invalid", 2, 5),
		record("b@gmail.com", 1, 6), record("c@gmail.com", 1, 7), record("d@gmail.com", 2, 0), record("not-an-email", 2, 5)}
	result := linkAmandaContacts(context.Background(), rows, salt)
	if len(result) != 4 || !amandaCompanyFor(t, result, salt, "b@gmail.com").Conflict ||
		amandaCompanyFor(t, result, salt, "d@gmail.com").OwnerGroup != 0 ||
		amandaCompanyFor(t, result, salt, "a@xn--bcher-kva.invalid").CompanyID != 0 {
		t.Fatal("ambiguous associations or owner assignments leaked")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if linkAmandaContacts(ctx, rows, salt) != nil {
		t.Fatal("cancelled query returned partial history")
	}
}

func TestAmandaCompanyIndexPostgres(t *testing.T) {
	db, exec, count := amandaFixture(t)
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	ctx := context.Background()
	exec(`INSERT INTO okwhip_sourcing_companies VALUES
	(1,'private-company','gmail.com','candidate'), (2,'another','gmail.com','candidate'), (3,'archived','','candidate')`)
	exec(`INSERT INTO okwhip_sourcing_contacts VALUES
	(1,1,'one@gmail.com'), (2,1,'new@gmail.com'), (3,2,'other@gmail.com'),
	(4,1,'shared@gmail.com'), (5,2,'Shared@gmail.com'), (6,1,'hidden@gmail.com'), (7,3,'archived@gmail.com')`)
	exec(`INSERT INTO okwhip_customer_audit_archive VALUES ('company_contact',6,true), ('company',3,true)`)
	exec(`INSERT INTO okwhip_amanda_groups(id,actor,name) VALUES
	(1,7,'已报价'),(2,7,'官网询盘'),(3,7,'负责人 · PrivateName'),(4,8,'已成交'),(5,7,'老客户')`)
	exec(`INSERT INTO okwhip_amanda_group_members(group_id,email_key,address) VALUES
	(1,'one@gmail.com','one@gmail.com'),(2,'one@gmail.com','one@gmail.com'),(3,'one@gmail.com','one@gmail.com'),
	(4,'one@gmail.com','one@gmail.com'),(5,'shared@gmail.com','shared@gmail.com'),(5,'hidden@gmail.com','hidden@gmail.com')`)
	exec(`INSERT INTO okwhip_outreach_deliveries(reference,email,company_domain,mailbox,scheduled_at,next_at,state,sent_at,evidence,actor)
    VALUES ('a','one@gmail.com','gmail.com',?,1,1,'accepted',100,'{}',7),
    ('b','one@gmail.com','gmail.com',?,1,1,'accepted',900,'{}',8),
    ('c','new@gmail.com','gmail.com',?,1,1,'rejected',950,'{}',7)`,
		outreachsmtp.AmandaEmail, outreachsmtp.AmandaEmail, outreachsmtp.AmandaEmail)
	exec(`INSERT INTO okwhip_amanda_messages(actor,thread_ref,delivery_ref,direction,event_key,stamp,content)
	VALUES (7,'a','a','in','one',200,'private-body'), (8,'b','b','in','two',999,'other-body')`)
	data, err := AmandaSendIndex(ctx, db, 7, AmandaSendIndexInput{})
	if err != nil || len(data.Companies) != 4 {
		t.Fatalf("unexpected index size %d, err=%v", len(data.Companies), err)
	}
	first := amandaCompanyFor(t, data.Companies, data.Salt, "new@gmail.com")
	if first.CompanyID != 1 || !first.Quoted || !first.Inquiry || first.Deal || first.Returning ||
		first.SentAt != 100 || first.ReceivedAt != 200 || first.OwnerGroup != 3 || first.OwnerVersion != 1 {
		t.Fatalf("incorrect company history %+v", first)
	}
	other := amandaCompanyFor(t, data.Companies, data.Salt, "other@gmail.com")
	shared := amandaCompanyFor(t, data.Companies, data.Salt, "shared@gmail.com")
	if other.CompanyID != 2 || shared.CompanyID != 0 || other.amandaCompanyHistory != (amandaCompanyHistory{}) || shared.amandaCompanyHistory != (amandaCompanyHistory{}) {
		t.Fatal("gmail accounts crossed")
	}
	raw, err := json.Marshal(data)
	if err != nil || strings.ContainsAny(string(raw), "@") || strings.Contains(strings.ToLower(string(raw)), "private") || !strings.Contains(string(raw), `"quoted_group":true`) {
		t.Fatal("privacy or encoding mismatch")
	}
	if unauthorized, err := AmandaSendIndex(ctx, db, 8, AmandaSendIndexInput{}); err == nil || unauthorized.Companies != nil {
		t.Fatal("non-owner received snapshot")
	}
	count("okwhip_amanda_messages", 2)
	count("okwhip_sourcing_contacts", 7)
}
