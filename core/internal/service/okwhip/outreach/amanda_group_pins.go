package outreach

import (
	"context"
	"encoding/json"

	"github.com/gogf/gf/v2/database/gdb"
)

// The pin set survives an empty order. Only the first visit to shortcuts
// creates groups. A later visit must never re-create a deleted or renamed one.
func (in AmandaGroupInput) applyPins(tx gdb.TX, actor int64) error {
	var raw []byte
	var expected int
	var match string
	if in.Action == "shortcuts" {
		row, err := tx.GetOne("SELECT version FROM okwhip_amanda_pin_sets WHERE actor=?", actor)
		if err != nil || !row.IsEmpty() {
			return err
		}
		row, err = tx.GetOne(`INSERT INTO okwhip_amanda_pin_sets(actor,version) VALUES(?,1)
 ON CONFLICT(actor) DO NOTHING RETURNING version`, actor)
		if err != nil || row.IsEmpty() {
			return err
		}
		names := []string{"展会客户", "官网询盘", "Facebook", "待跟进", "已报价", "寄样中", "已成交", "老客户"}
		expected = len(names)
		raw, err = json.Marshal(names)
		if err != nil {
			return err
		}
		// Resolve conflicts against the same (actor,lower(name)) index as
		// group creation. Preserve the existing name, version and members.
		if _, err = tx.Exec(`INSERT INTO okwhip_amanda_groups(actor,name)
 SELECT ?,wanted.value FROM jsonb_array_elements_text(?::jsonb) AS wanted(value)
 ON CONFLICT(actor,lower(name)) DO NOTHING`, actor, string(raw)); err != nil {
			return err
		}
		match = "lower(g.name)=lower(wanted.value)"
	} else {
		row, err := tx.GetOne(`UPDATE okwhip_amanda_pin_sets SET version=version+1
 WHERE actor=? AND version=? RETURNING version`, actor, *in.PinVersion)
		if err != nil {
			return err
		}
		if row.IsEmpty() {
			return ErrGroupChanged
		}
		if _, err = tx.Exec("DELETE FROM okwhip_amanda_group_pins WHERE actor=?", actor); err != nil {
			return err
		}
		expected = len(in.PinIDs)
		raw, err = json.Marshal(in.PinIDs)
		if err != nil {
			return err
		}
		match = "g.id=wanted.value::bigint"
	}

	// Both predicates are constants. Only bound values come from the caller.
	// A missing or foreign group rolls back both the order and version.
	result, err := tx.Exec(`INSERT INTO okwhip_amanda_group_pins(actor,slot,group_id)
 SELECT g.actor,wanted.slot,g.id FROM jsonb_array_elements_text(?::jsonb) WITH ORDINALITY AS wanted(value,slot)
 JOIN okwhip_amanda_groups g ON g.actor=? AND `+match, string(raw), actor)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != int64(expected) {
		return ErrGroupChanged
	}
	return nil
}

func (out *AmandaGroupData) loadPins(ctx context.Context, tx gdb.TX, actor int64) error {
	rows, err := tx.Ctx(ctx).GetAll(`SELECT h.version,p.group_id FROM okwhip_amanda_pin_sets h
 LEFT JOIN okwhip_amanda_group_pins p ON p.actor=h.actor WHERE h.actor=? ORDER BY p.slot`, actor)
	if err != nil {
		return err
	}
	for _, row := range rows {
		out.PinVersion = row["version"].Int64()
		if id := row["group_id"].Int64(); id > 0 {
			out.PinIDs = append(out.PinIDs, id)
		}
	}
	return nil
}
