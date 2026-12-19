package outreach

import (
	"context"
	"errors"
	"slices"
	"testing"

	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"billionmail-core/internal/service/okwhip/strictjson"
)

func TestAmandaGroupPinsValidation(t *testing.T) {
	// This is the same strict field decoder used by the existing controller.
	valid := func(body string) bool {
		var in AmandaGroupInput
		return strictjson.Decode([]byte(body), &in) == nil && in.validate() == nil
	}
	for _, body := range []string{
		`{"action":"shortcuts"}`,
		`{"action":"set_pins","pin_version":1,"pin_ids":[],"confirmed":true}`,
		`{"action":"set_pins","pin_version":2,"pin_ids":[8,7,6,5,4,3,2,1],"confirmed":true}`,
	} {
		if !valid(body) {
			t.Fatalf("valid pin action rejected: %s", body)
		}
	}
	for _, body := range []string{
		`{"action":"shortcuts","confirmed":true}`,
		`{"action":"shortcuts","group_id":3}`,
		`{"action":"shortcuts","pin_ids":[]}`,
		`{"action":"list","pin_version":0}`,
		`{"action":"members","group_id":1,"pin_ids":[1]}`,
		`{"action":"create","name":"new","confirmed":true,"pin_version":2}`,
		`{"action":"delete","group_id":1,"version":1,"confirmed":true,"pin_ids":[]}`,
		`{"action":"set_pins","pin_ids":[],"confirmed":true}`,
		`{"action":"set_pins","pin_version":1,"confirmed":true}`,
		`{"action":"set_pins","pin_version":1,"pin_ids":[]}`,
		`{"action":"set_pins","pin_version":0,"pin_ids":[],"confirmed":true}`,
		`{"action":"set_pins","pin_version":1,"pin_ids":[1,1],"confirmed":true}`,
		`{"action":"set_pins","pin_version":1,"pin_ids":[0],"confirmed":true}`,
		`{"action":"set_pins","pin_version":1,"pin_ids":[-1],"confirmed":true}`,
		`{"action":"set_pins","pin_version":1,"pin_ids":[1,2,3,4,5,6,7,8,9],"confirmed":true}`,
		`{"action":"set_pins","pin_version":1,"pin_ids":[],"confirmed":true,"group_id":4}`,
		`{"action":"set_pins","pin_version":1,"pin_ids":[],"confirmed":true,"actor":7}`,
	} {
		if valid(body) {
			t.Fatalf("invalid pin action accepted: %s", body)
		}
	}
}

func TestAmandaGroupPinsPostgres(t *testing.T) {
	db, exec, count := amandaFixture(t)
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	ctx := context.Background()
	const owner int64 = 7
	list := AmandaGroupInput{Action: "list"}
	shortcuts := AmandaGroupInput{Action: "shortcuts"}
	save := func(v int64, ids []int64) AmandaGroupInput {
		return AmandaGroupInput{Action: "set_pins", Confirmed: true, PinVersion: &v, PinIDs: ids}
	}
	run := func(in AmandaGroupInput) AmandaGroupData {
		t.Helper()
		data, err := AmandaGroups(ctx, db, owner, in)
		if err != nil || data.PinIDs == nil {
			t.Fatalf("%s failed or null pins: %v", in.Action, err)
		}
		return data
	}
	check := func(got AmandaGroupData, v int64, ids []int64) {
		t.Helper()
		if got.PinVersion != v || !slices.Equal(got.PinIDs, ids) {
			t.Fatalf("expected v%d %v, got v%d %v", v, ids, got.PinVersion, got.PinIDs)
		}
	}
	reject := func(in AmandaGroupInput) {
		t.Helper()
		if data, err := AmandaGroups(ctx, db, owner, in); !errors.Is(err, ErrGroupChanged) || data.PinVersion != 0 || len(data.PinIDs) != 0 {
			t.Fatalf("expected stale or foreign group rejection for %s, got %v", in.Action, err)
		}
	}
	if _, err := AmandaGroups(ctx, db, owner+1, shortcuts); !errors.Is(err, ErrPaused) {
		t.Fatal("unauthorized initialization")
	}
	check(run(list), 0, nil)
	reject(save(1, []int64{}))
	create := func(name string) int64 {
		return run(AmandaGroupInput{Action: "create", Name: name, Confirmed: true}).GroupID
	}
	existing := create("faceBOOK")
	custom := create("Custom")
	spare := create("Not pinned")
	add := AmandaGroupInput{Action: "add", GroupID: existing, Version: 1, Confirmed: true, Recipients: []string{"Buyer@vendor.invalid"}}
	check(run(add), 0, nil)
	get := AmandaGroupInput{Action: "members", GroupID: existing}
	check(run(get), 0, nil)
	count("okwhip_amanda_groups", 3)
	count("okwhip_amanda_pin_sets", 0)

	// Two tabs opening shortcuts at once must see the same eight pins.
	type result struct {
		data AmandaGroupData
		err  error
	}
	race := func(first, second AmandaGroupInput) (result, result) {
		start := make(chan struct{})
		done := make(chan result, 2)
		for _, in := range []AmandaGroupInput{first, second} {
			go func(in AmandaGroupInput) {
				<-start
				data, err := AmandaGroups(ctx, db, owner, in)
				done <- result{data, err}
			}(in)
		}
		close(start)
		return <-done, <-done
	}
	a, b := race(shortcuts, shortcuts)
	ids := a.data.PinIDs
	if a.err != nil || b.err != nil || len(ids) != 8 || len(a.data.Groups) != 10 || ids[2] != existing || a.data.PinVersion != 1 {
		t.Fatalf("non-atomic initialization: %v %v", a.err, b.err)
	}
	check(b.data, 1, ids)
	byID := map[int64]AmandaGroup{}
	for _, group := range a.data.Groups {
		byID[group.ID] = group
	}
	for i, name := range []string{"展会客户", "官网询盘", "faceBOOK", "待跟进", "已报价", "寄样中", "已成交", "老客户"} {
		g := byID[ids[i]]
		if g.Name != name || i != 2 && g.Count != 0 {
			t.Fatal("wrong shortcut label, order or count")
		}
	}
	member := run(get)
	check(member, 1, ids)
	if !slices.Equal(member.Recipients, add.Recipients) || byID[existing].Version != 2 {
		t.Fatal("initialization changed existing group")
	}
	exec("INSERT INTO okwhip_amanda_groups(id,actor,name) VALUES(10001,8,'Foreign')")
	reject(save(1, []int64{custom, 10001}))
	reject(save(1, []int64{custom, 10002}))
	check(run(list), 1, ids)
	order := []int64{custom, ids[0], existing}
	check(run(save(1, order)), 2, order)
	reject(save(1, ids))
	check(run(AmandaGroupInput{Action: "rename", GroupID: existing, Name: "Renamed", Version: 2, Confirmed: true}), 2, order)
	check(run(AmandaGroupInput{Action: "delete", GroupID: spare, Version: 1, Confirmed: true}), 2, order)
	del := AmandaGroupInput{Action: "delete", GroupID: ids[0], Version: 2, Confirmed: true}
	reject(del)
	check(run(shortcuts), 2, order)
	del.Version = 1
	order = []int64{custom, existing}
	check(run(del), 3, order)
	reject(save(2, []int64{custom}))
	check(run(shortcuts), 3, order)
	count("okwhip_amanda_groups WHERE actor=7", 8)
	count("okwhip_amanda_groups WHERE actor=7 AND lower(name) IN ('facebook','展会客户')", 0)

	// A concurrent stale save must not overwrite the winner or its version.
	a, b = race(save(3, []int64{custom}), save(3, []int64{existing}))
	if a.err != nil {
		a, b = b, a
	}
	if a.err != nil || !errors.Is(b.err, ErrGroupChanged) || len(a.data.PinIDs) != 1 || a.data.PinVersion != 4 {
		t.Fatalf("concurrent save: %v %v", a.err, b.err)
	}
	check(run(list), 4, a.data.PinIDs)
	check(run(save(4, []int64{})), 5, nil)
	check(run(shortcuts), 5, nil)
	check(run(get), 5, nil)
	count("okwhip_amanda_pin_sets WHERE actor=7 AND version=5", 1)
	count("okwhip_amanda_group_pins", 0)
	count("okwhip_amanda_group_members", 1)
	count("okwhip_outreach_deliveries", 0)
	count("okwhip_bulk_mail_consent_events", 0)
}
