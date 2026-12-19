package outreach

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/outreachsmtp"
)

func TestAmandaGroupValidation(t *testing.T) {
	for _, name := range []string{"", " \t", "a\nb", "a\u202eb", "\u0000", strings.Repeat("展", 61)} {
		in := AmandaGroupInput{Action: "create", Name: name, Confirmed: true}
		if !errors.Is(in.validate(), ErrGroupName) {
			t.Fatal("unsafe or empty group name accepted")
		}
	}
	in := AmandaGroupInput{Action: "create", Name: "  " + strings.Repeat("展", 60) + " ", Confirmed: true}
	if in.validate() != nil || in.Name != strings.Repeat("展", 60) {
		t.Fatal("60-character name failed")
	}
	for _, v := range []AmandaGroupInput{
		{}, {Action: "list", GroupID: 1}, {Action: "members"}, {Action: "members", GroupID: 1, Recipients: []string{"other@example.invalid"}},
		{Action: "create", Name: "A"}, {Action: "create", Name: "A", Version: 1, Confirmed: true},
		{Action: "rename", Name: "B", GroupID: 1, Confirmed: true}, {Action: "delete", GroupID: 1, Version: 1},
		{Action: "add", GroupID: 1, Version: 1, Confirmed: true}, {Action: "remove", GroupID: 1, Version: 1, Recipients: []string{"a@example.invalid"}},
	} {
		if v.validate() == nil {
			t.Fatal("invalid or unconfirmed group action accepted")
		}
	}
	for _, address := range []string{"\na@b.invalid", "Buyer <buyer@trade.invalid>", "a@trade.invalid,b@trade.invalid", "=a@trade.invalid", "'+a@trade.invalid", "no-at-sign"} {
		if _, err := groupMembers([]string{"ok@example.invalid", address}); !errors.Is(err, ErrGroupInput) {
			t.Fatal("unsafe recipient accepted")
		}
	}
	members, err := groupMembers([]string{" Buyer@BÜCHER.invalid ", "buyER@xn--bcher-kva.invalid", "Buyer+Tag@EXAMPLE.invalid"})
	if err != nil || !slices.Equal(members, []string{"Buyer@xn--bcher-kva.invalid", "Buyer+Tag@example.invalid"}) {
		t.Fatal("domain normalization or delivery spelling mismatch")
	}
	if _, err := groupMembers(make([]string, 1001)); !errors.Is(err, ErrGroupCapacity) {
		t.Fatal("oversize request accepted")
	}
}

func TestAmandaGroupsPostgres(t *testing.T) {
	db, exec, count := amandaFixture(t)
	const owner int64 = 7
	ctx := context.Background()
	list := AmandaGroupInput{Action: "list"}
	run := func(in AmandaGroupInput) AmandaGroupData {
		t.Helper()
		data, err := AmandaGroups(ctx, db, owner, in)
		if err != nil || data.Groups == nil || data.Recipients == nil {
			t.Fatalf("%s failed: %v", in.Action, err)
		}
		return data
	}
	fail := func(actor int64, in AmandaGroupInput, want error) {
		t.Helper()
		data, err := AmandaGroups(ctx, db, actor, in)
		if !errors.Is(err, want) || len(data.Groups) != 0 || len(data.Recipients) != 0 || data.GroupID != 0 {
			t.Fatalf("%s expected %v, got %v", in.Action, want, err)
		}
	}
	check := func(data AmandaGroupData, name string, version int64, want []string) {
		t.Helper()
		for _, g := range data.Groups {
			if g.ID == data.GroupID && g.Name == name && g.Version == version && g.Count == len(want) && slices.Equal(data.Recipients, want) {
				return
			}
		}
		t.Fatalf("group state, version, count or recipients differ for %s version %d", name, version)
	}
	fail(owner, list, ErrPaused)
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	fail(owner+1, list, ErrPaused)
	if got := run(list); len(got.Groups) != 0 || got.GroupID != 0 || len(got.Recipients) != 0 {
		t.Fatal("nonempty list")
	}

	// Group editing remains available at zero quota. Keep even a suppressed
	// contact in a group without modifying its suppression or consent state.
	now := time.Now().Unix()
	exec("INSERT INTO okwhip_outreach_deliveries(reference,email,company_domain,mailbox,scheduled_at,next_at,state,sent_at,evidence,actor) "+
		"SELECT 'used-'||n,'used'||n||'@example.invalid','example.invalid',?, ?,?,'accepted',?,'{}',7 FROM generate_series(1,5) AS n", outreachsmtp.AmandaEmail, now, now, now)
	exec("INSERT INTO okwhip_suppressions(kind,value,reason,source,created_at,updated_at,created_by) VALUES ('email','buyer@trade.invalid','test','test',1,1,'7')")
	exec("INSERT INTO okwhip_sourcing_companies VALUES (1,'Example','trade.invalid','candidate')")
	exec("INSERT INTO okwhip_sourcing_contacts VALUES (1,1,'Buyer@trade.invalid')")
	st, err := AmandaStatusFor(ctx, db, owner, AmandaLookup{})
	if err != nil || !st.CanSetLimit || st.Remaining != 0 {
		t.Fatal("fixture quota mismatch")
	}

	create := AmandaGroupInput{Action: "create", Name: "  Expo  ", Confirmed: true}
	fail(owner+1, create, ErrPaused)
	first := run(create)
	check(first, "Expo", 1, nil)
	id := first.GroupID
	create.Name = "EXPO"
	fail(owner, create, ErrGroupName)
	create.Name = "官网询盘"
	second := run(create)
	check(second, create.Name, 1, nil)
	if second.GroupID == id || len(second.Groups) != 2 {
		t.Fatal("new group not independent")
	}
	if got := run(list); len(got.Groups) != 2 || got.GroupID != 0 || len(got.Recipients) != 0 {
		t.Fatal("unexpected metadata listing")
	}

	get := AmandaGroupInput{Action: "members", GroupID: id}
	add := AmandaGroupInput{Action: "add", GroupID: id, Version: 1, Confirmed: true, Recipients: []string{"Buyer@TRADE.invalid", "buyer@trade.invalid", "Chef@food.invalid"}}
	fail(owner+1, add, ErrPaused)
	members := []string{"Buyer@trade.invalid", "Chef@food.invalid"}
	check(run(add), "Expo", 2, members)
	fail(owner, add, ErrGroupChanged)
	check(run(get), "Expo", 2, members)
	rename := AmandaGroupInput{Action: "rename", GroupID: id, Version: 2, Confirmed: true, Name: "官网询盘"}
	fail(owner, rename, ErrGroupName)
	rename.Name = "新展会"
	check(run(rename), "新展会", 3, members)
	remove := AmandaGroupInput{Action: "remove", GroupID: id, Version: 3, Recipients: []string{"chef@food.invalid", "missing@food.invalid"}, Confirmed: true}
	fail(owner, remove, ErrGroupChanged)
	check(run(get), "新展会", 3, members)
	remove.Recipients = remove.Recipients[:1]
	check(run(remove), "新展会", 4, members[:1])

	// Rotation of the designated owner must not expose another actor's groups.
	t.Setenv(amandaOwnerEnv, "8")
	fail(8, get, ErrGroupChanged)
	fail(8, AmandaGroupInput{Action: "delete", GroupID: id, Version: 4, Confirmed: true}, ErrGroupChanged)
	t.Setenv(amandaOwnerEnv, "7")
	check(run(get), "新展会", 4, members[:1])

	add.GroupID = second.GroupID
	add.Recipients = []string{members[0]}
	for i := 1; i < 1000; i++ {
		add.Recipients = append(add.Recipients, fmt.Sprintf("user%d@example.invalid", i))
	}
	check(run(add), create.Name, 2, add.Recipients)
	full := add
	full.Version = 2
	full.Recipients = []string{"overflow@trade.invalid"}
	fail(owner, full, ErrGroupCapacity)
	check(run(AmandaGroupInput{Action: "members", GroupID: second.GroupID}), create.Name, 2, add.Recipients)

	del := AmandaGroupInput{Action: "delete", GroupID: id, Version: 3, Confirmed: true}
	fail(owner, del, ErrGroupChanged)
	del.Version = 4
	if data := run(del); data.GroupID != 0 || len(data.Recipients) != 0 || len(data.Groups) != 1 || data.Groups[0].ID != second.GroupID {
		t.Fatal("deletion affected other groups")
	}
	fail(owner, get, ErrGroupChanged)
	count("okwhip_amanda_group_members", 1000)
	count("okwhip_amanda_group_members WHERE email_key='buyer@trade.invalid'", 1)
	count("okwhip_sourcing_contacts", 1)
	count("okwhip_suppressions WHERE value='buyer@trade.invalid'", 1)
	count("okwhip_bulk_mail_consent_events", 0)
	count("okwhip_bulk_mail_reviews", 0)
	count("okwhip_outreach_deliveries", 5)
	count("okwhip_mail_https_dispatch", 0)
	count("okwhip_unsubscribe_tokens", 0)
}
