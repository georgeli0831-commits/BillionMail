package outreach

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"github.com/google/uuid"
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

func TestAmandaGroupProfileValidation(t *testing.T) {
	profile := AmandaGroupProfile{Email: "Buyer@BÜCHER.invalid", Contact: "  Alice  ", Company: "Example Foods"}
	valid := AmandaGroupInput{Action: "profiles", GroupID: 1, Version: 2, Confirmed: true, Profiles: []AmandaGroupProfile{profile}}
	in := valid
	if in.validate() != nil || in.Profiles[0].Email != "buyer@xn--bcher-kva.invalid" || in.Profiles[0].Contact != "Alice" {
		t.Fatal("profile normalization")
	}
	for _, ch := range "@{}<>\u0000\u007f\u200b\u2028\u2029" {
		bad := "Al" + string(ch) + "ice"
		for _, v := range []AmandaGroupProfile{{Email: profile.Email, Contact: bad}, {Email: profile.Email, Company: bad}} {
			in = valid
			in.Profiles = []AmandaGroupProfile{v}
			if !errors.Is(in.validate(), ErrProfileInput) {
				t.Fatalf("unsafe customer field %U accepted", ch)
			}
		}
	}
	for _, v := range []AmandaGroupProfile{{Email: profile.Email, Contact: "Alice"}, {Email: profile.Email, Company: "Example"}} {
		raw, err := json.Marshal(v)
		var fields map[string]string
		if err != nil || json.Unmarshal(raw, &fields) != nil || len(fields) != 3 || fields["email"] != v.Email || fields["company"] != v.Company || fields["contact"] != v.Contact {
			t.Fatal("empty customer fields must be JSON strings")
		}
	}
	for _, p := range []AmandaGroupProfile{
		{Email: profile.Email},
		{Email: "bad", Contact: "Alice"},
		{Email: profile.Email, Contact: strings.Repeat("林", 101)},
		{Email: profile.Email, Company: strings.Repeat("中", 181)},
		{Email: profile.Email, Contact: "John\r\nOther"},
		{Email: profile.Email, Company: "\u202e"},
		{Email: profile.Email, Company: "'=SUM(A1:A2)"},
	} {
		in = valid
		in.Profiles = []AmandaGroupProfile{p}
		if !errors.Is(in.validate(), ErrProfileInput) {
			t.Fatal("invalid profile accepted")
		}
	}
	in = valid
	in.Profiles = append(in.Profiles, AmandaGroupProfile{Email: "BUYER@xn--bcher-kva.invalid", Contact: "Else"})
	if !errors.Is(in.validate(), ErrProfileInput) {
		t.Fatal("duplicate aliases")
	}
	for _, action := range []string{"add", "remove", "members", "list", "shortcuts", "delete", "rename", "create", "set_pins"} {
		in = valid
		in.Action = action
		if action == "add" || action == "remove" {
			in.Recipients = []string{"else@example.invalid"}
		}
		if in.validate() == nil {
			t.Fatalf("unscoped profiles accepted by %s", action)
		}
	}
	for _, missing := range []string{"confirmation", "version", "group", "rows"} {
		in = valid
		switch missing {
		case "confirmation":
			in.Confirmed = false
		case "version":
			in.Version = 0
		case "group":
			in.GroupID = 0
		case "rows":
			in.Profiles = nil
		}
		if in.validate() == nil {
			t.Fatal("missing " + missing)
		}
	}
}

func TestAmandaGroupProfilesPostgres(t *testing.T) {
	db, exec, count := amandaFixture(t)
	ctx := context.Background()
	const owner int64 = 7
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	run := func(in AmandaGroupInput) AmandaGroupData {
		t.Helper()
		data, err := AmandaGroups(ctx, db, owner, in)
		if err != nil {
			t.Fatalf("%s: %v", in.Action, err)
		}
		return data
	}
	fail := func(in AmandaGroupInput, want error) {
		t.Helper()
		data, err := AmandaGroups(ctx, db, owner, in)
		if !errors.Is(err, want) || len(data.Profiles) != 0 || len(data.Recipients) != 0 {
			t.Fatalf("expected %v, got %v", want, err)
		}
	}
	first := run(AmandaGroupInput{Action: "create", Name: "One", Confirmed: true}).GroupID
	second := run(AmandaGroupInput{Action: "create", Name: "Two", Confirmed: true}).GroupID
	const buyer = "Alice@trade.invalid"
	const chef = "chef@food.invalid"
	legacy := run(AmandaGroupInput{Action: "add", GroupID: first, Version: 1, Confirmed: true, Recipients: []string{buyer, chef}})
	if len(legacy.Profiles) != 0 {
		t.Fatal("legacy addresses should not acquire guessed names")
	}
	fill := AmandaGroupInput{Action: "profiles", GroupID: first, Version: 2, Confirmed: true, Profiles: []AmandaGroupProfile{
		{Email: chef, Company: "Kitchen"},
		{Email: "alice@TRADE.invalid", Contact: "Alex"},
	}}
	expected := []AmandaGroupProfile{{Email: buyer, Contact: "Alex"}, {Email: chef, Company: "Kitchen"}}
	if !slices.Equal(run(fill).Profiles, expected) {
		t.Fatal("backfill must preserve membership order and spelling")
	}
	fail(fill, ErrGroupChanged)
	fill.Version = 3
	fill.Profiles = []AmandaGroupProfile{{Email: buyer, Company: "Wrong"}, {Email: "absent@trade.invalid", Company: "Other"}}
	fail(fill, ErrGroupChanged)
	fill.Profiles = []AmandaGroupProfile{{Email: chef, Contact: "New Contact"}, {Email: buyer, Contact: "Conflict"}}
	fail(fill, ErrProfileConflict)
	get := AmandaGroupInput{Action: "members", GroupID: first}
	if !slices.Equal(run(get).Profiles, expected) {
		t.Fatal("partial write despite a rejected batch")
	}
	other := run(AmandaGroupInput{Action: "add", GroupID: second, Version: 1, Confirmed: true, Recipients: []string{"alice@trade.invalid"}, Profiles: []AmandaGroupProfile{{Email: buyer, Company: "Example Foods"}}})
	expected[0].Company = "Example Foods"
	if !slices.Equal(run(get).Profiles, expected) || !slices.Equal(other.Profiles, []AmandaGroupProfile{{Email: "alice@trade.invalid", Contact: "Alex", Company: "Example Foods"}}) {
		t.Fatal("same-owner profile not shared")
	}
	count("okwhip_amanda_group_profiles WHERE content LIKE '%Example Foods%' OR content LIKE '%Kitchen%'", 0)
	for _, action := range []string{"list", "shortcuts"} {
		if len(run(AmandaGroupInput{Action: action}).Profiles) != 0 {
			t.Fatal("group metadata leaked profiles")
		}
	}
	t.Setenv(amandaOwnerEnv, "8")
	id := int64(8)
	another, err := AmandaGroups(ctx, db, id, AmandaGroupInput{Action: "create", Name: "Second owner", Confirmed: true})
	if err != nil {
		t.Fatal(err)
	}
	nested, err := AmandaGroups(ctx, db, id, AmandaGroupInput{Action: "add", GroupID: another.GroupID, Version: 1, Confirmed: true, Recipients: []string{buyer}})
	if err != nil || len(nested.Profiles) != 0 {
		t.Fatal("cross-owner data returned")
	}
	t.Setenv(amandaOwnerEnv, "7")

	review, err := bulkmail.SubmitManualReview(ctx, db, owner, bulkmail.ManualReviewInput{Addresses: "ALICE@trade.invalid", IdempotencyKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	request := AmandaBatchDraftInput{Action: "get", ReviewIDs: []int64{review.ID}}
	draft, err := AmandaBatchDraft(ctx, db, owner, request)
	if err != nil || len(draft.Eligible) != 1 || len(draft.Profiles) != 1 || draft.Profiles[0].Email != draft.Eligible[0] || draft.Profiles[0].Contact != "Alex" || draft.Profiles[0].Company != "Example Foods" {
		t.Fatalf("restored draft must include only eligible members: %v", err)
	}
	if list, err := AmandaBatchDraft(ctx, db, owner, AmandaBatchDraftInput{Action: "list"}); err != nil || len(list.Profiles) != 0 {
		t.Fatal("draft metadata exposed a profile")
	}
	run(AmandaGroupInput{Action: "remove", GroupID: first, Version: 3, Confirmed: true, Recipients: []string{buyer}})
	count("okwhip_amanda_group_profiles WHERE actor=7", 2)
	run(AmandaGroupInput{Action: "delete", GroupID: second, Version: 2, Confirmed: true})
	count("okwhip_amanda_group_profiles WHERE actor=7", 1)
	if restored, err := AmandaBatchDraft(ctx, db, owner, request); err != nil || len(restored.Profiles) != 0 {
		t.Fatal("removed profile returned")
	}
	exec("UPDATE okwhip_amanda_group_profiles SET content='invalid' WHERE actor=7")
	fail(get, ErrUnavailable)
	count("okwhip_outreach_deliveries", 0)
	count("okwhip_amanda_messages", 0)
	count("okwhip_bulk_mail_consent_events", 0)
}

func TestAmandaGroupProfilesFullPostgres(t *testing.T) {
	db, _, count := amandaFixture(t)
	ctx := context.Background()
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	group, err := AmandaGroups(ctx, db, 7, AmandaGroupInput{Action: "create", Name: "Full", Confirmed: true})
	if err != nil {
		t.Fatal(err)
	}
	add := AmandaGroupInput{Action: "add", GroupID: group.GroupID, Version: 1, Confirmed: true}
	for i := 0; i < 1000; i++ {
		email := fmt.Sprintf("buyer%d@example.invalid", i)
		add.Recipients = append(add.Recipients, email)
		add.Profiles = append(add.Profiles, AmandaGroupProfile{Email: email, Contact: fmt.Sprintf("Name %d", i), Company: "Sample"})
	}
	if result, err := AmandaGroups(ctx, db, 7, add); err != nil || !slices.Equal(add.Profiles, result.Profiles) {
		t.Fatalf("1000 profiles: %v", err)
	}
	count("okwhip_amanda_group_profiles", 1000)
	count("okwhip_outreach_deliveries", 0)
}
