package outreach

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/suppression"
	"github.com/gogf/gf/v2/database/gdb"
)

var (
	ErrGroupInput    = errors.New("请核对分组操作、邮箱格式并确认本次更改")
	ErrGroupName     = errors.New("分组名需为 1 至 60 个字符，且不能与已有分组重名")
	ErrGroupChanged  = errors.New("分组或成员已变化，请刷新分组后重试")
	ErrGroupCapacity = errors.New("每个分组最多 1,000 人，请减少本次选择")
)

type AmandaGroupInput struct {
	Action     string   `json:"action"`
	GroupID    int64    `json:"group_id"`
	Name       string   `json:"name"`
	Recipients []string `json:"recipients"`
	Version    int64    `json:"version"`
	Confirmed  bool     `json:"confirmed"`
	PinIDs     []int64  `json:"pin_ids"`
	PinVersion *int64   `json:"pin_version,omitempty"`
}

type AmandaGroup struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Count   int    `json:"count"`
	Version int64  `json:"version"`
}

type AmandaGroupData struct {
	Groups     []AmandaGroup `json:"groups"`
	GroupID    int64         `json:"group_id"`
	Recipients []string      `json:"recipients"`
	PinIDs     []int64       `json:"pin_ids"`
	PinVersion int64         `json:"pin_version"`
}

func groupControl(s string) bool {
	return !utf8.ValidString(s) || strings.IndexFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp)
	}) >= 0
}

// Keep the first spelling of each local part, using exactly the same
// normalized lookup key as the preflight and suppression checks.
func groupMembers(addresses []string) ([]string, error) {
	if len(addresses) == 0 {
		return nil, ErrGroupInput
	}
	if len(addresses) > bulkmail.MaxAmandaRecipients {
		return nil, ErrGroupCapacity
	}
	result := make([]string, 0, len(addresses))
	seen := make(map[string]bool, len(addresses))
	for _, raw := range addresses {
		if groupControl(raw) {
			return nil, ErrGroupInput
		}
		address := strings.TrimSpace(raw)
		key, err := suppression.Normalize("email", address)
		if err != nil || len(key) > 320 {
			return nil, ErrGroupInput
		}
		local, _, _ := strings.Cut(address, "@")
		// Reject spreadsheet formula prefixes even when quoted.
		if prefix := strings.TrimPrefix(local, "'"); prefix != "" && strings.ContainsRune("=+-@", rune(prefix[0])) {
			return nil, ErrGroupInput
		}
		if !seen[key] {
			result = append(result, local+key[strings.LastIndexByte(key, '@'):])
			seen[key] = true
		}
	}
	return result, nil
}

func (in *AmandaGroupInput) validate() error {
	if in.Action == "set_pins" {
		if !in.Confirmed || in.GroupID != 0 || in.Name != "" || in.Recipients != nil || in.Version != 0 ||
			in.PinVersion == nil || *in.PinVersion <= 0 || in.PinIDs == nil || len(in.PinIDs) > 8 {
			return ErrGroupInput
		}
		seen := make(map[int64]bool, len(in.PinIDs))
		for _, id := range in.PinIDs {
			if id <= 0 || seen[id] {
				return ErrGroupInput
			}
			seen[id] = true
		}
		return nil
	}
	if in.PinIDs != nil || in.PinVersion != nil {
		return ErrGroupInput
	}
	switch in.Action {
	case "list", "members", "create", "rename", "delete", "add", "remove", "shortcuts":
	default:
		return ErrGroupInput
	}
	read := in.Action == "list" || in.Action == "members" || in.Action == "shortcuts"
	target := in.Action != "list" && in.Action != "create" && in.Action != "shortcuts"
	if read == in.Confirmed || target && in.GroupID <= 0 || !target && in.GroupID != 0 {
		return ErrGroupInput
	}
	if target && !read {
		if in.Version <= 0 {
			return ErrGroupInput
		}
	} else if in.Version != 0 {
		return ErrGroupInput
	}

	if in.Action == "create" || in.Action == "rename" {
		if groupControl(in.Name) {
			return ErrGroupName
		}
		in.Name = strings.TrimSpace(in.Name)
		if in.Name == "" || utf8.RuneCountInString(in.Name) > 60 {
			return ErrGroupName
		}
	} else if in.Name != "" {
		return ErrGroupInput
	}
	if in.Action == "add" || in.Action == "remove" {
		members, err := groupMembers(in.Recipients)
		if err != nil {
			return err
		}
		in.Recipients = members
	} else if len(in.Recipients) != 0 {
		return ErrGroupInput
	}
	return nil
}

// Membership is a private address selection. No permission, customer,
// suppression, immutable review or delivery record is created or changed.
func AmandaGroups(ctx context.Context, db gdb.DB, actor int64, in AmandaGroupInput) (AmandaGroupData, error) {
	if err := in.validate(); err != nil {
		return AmandaGroupData{}, err
	}
	out := AmandaGroupData{Groups: []AmandaGroup{}, Recipients: []string{}, PinIDs: []int64{}}
	err := liveAmanda().transaction(ctx, db, actor, AmandaLookup{}, func(ctx context.Context, tx gdb.TX, a amandaSnapshot) error {
		if !a.status.CanSetLimit {
			return ErrPaused
		}
		id, err := in.apply(ctx, tx, a.actor)
		if err != nil {
			return err
		}
		out.GroupID = id
		if err := out.loadPins(ctx, tx, a.actor); err != nil {
			return err
		}
		return out.load(ctx, tx, a.actor)
	})
	if err != nil {
		return AmandaGroupData{}, safe(err)
	}
	return out, nil
}

// The owner's transaction holds the shared delivery mutex. Require the
// version that was presented to the operator even when writes serialize.
func (in AmandaGroupInput) apply(ctx context.Context, tx gdb.TX, actor int64) (int64, error) {
	tx = tx.Ctx(ctx)
	switch in.Action {
	case "list", "members":
		return in.GroupID, nil
	case "shortcuts", "set_pins":
		return 0, in.applyPins(tx, actor)
	case "create":
		row, err := tx.GetOne("INSERT INTO okwhip_amanda_groups(actor,name) VALUES(?,?) ON CONFLICT DO NOTHING RETURNING id", actor, in.Name)
		if err != nil {
			return 0, err
		}
		if row.IsEmpty() {
			return 0, ErrGroupName
		}
		return row["id"].Int64(), nil
	case "delete":
		// The foreign key removes this slot with its group. A stale delete
		// rolls back the version change as well.
		if _, err := tx.Exec(`UPDATE okwhip_amanda_pin_sets h SET version=h.version+1
 FROM okwhip_amanda_group_pins p WHERE h.actor=? AND p.actor=h.actor AND p.group_id=?`, actor, in.GroupID); err != nil {
			return 0, err
		}
		row, err := tx.GetOne("DELETE FROM okwhip_amanda_groups WHERE id=? AND actor=? AND version=? RETURNING id", in.GroupID, actor, in.Version)
		if err != nil {
			return 0, err
		}
		if row.IsEmpty() {
			return 0, ErrGroupChanged
		}
		return 0, nil
	case "rename":
		row, err := tx.GetOne("SELECT id FROM okwhip_amanda_groups WHERE actor=? AND lower(name)=lower(?) AND id<>?", actor, in.Name, in.GroupID)
		if err != nil {
			return 0, err
		}
		if !row.IsEmpty() {
			return 0, ErrGroupName
		}
	}
	row, err := tx.GetOne(`UPDATE okwhip_amanda_groups SET version=version+1,name=COALESCE(NULLIF(?,''),name)
 WHERE id=? AND actor=? AND version=? RETURNING id`, in.Name, in.GroupID, actor, in.Version)
	if err != nil {
		return 0, err
	}
	if row.IsEmpty() {
		return 0, ErrGroupChanged
	}
	switch in.Action {
	case "add":
		args := make([]any, 0, len(in.Recipients)*3)
		for _, address := range in.Recipients {
			args = append(args, in.GroupID, strings.ToLower(address), address)
		}
		values := strings.TrimSuffix(strings.Repeat("(?,?,?),", len(in.Recipients)), ",")
		_, err = tx.Exec("INSERT INTO okwhip_amanda_group_members(group_id,email_key,address) VALUES "+values+" ON CONFLICT(group_id,email_key) DO NOTHING", args...)
	case "remove":
		args := []any{in.GroupID}
		for _, address := range in.Recipients {
			args = append(args, strings.ToLower(address))
		}
		marks := strings.TrimSuffix(strings.Repeat("?,", len(in.Recipients)), ",")
		removed, e := tx.Exec("DELETE FROM okwhip_amanda_group_members WHERE group_id=? AND email_key IN ("+marks+")", args...)
		if e != nil {
			return 0, e
		}
		n, e := removed.RowsAffected()
		if e != nil || n != int64(len(in.Recipients)) {
			return 0, ErrGroupChanged
		}
	}
	return in.GroupID, err
}

func (out *AmandaGroupData) load(ctx context.Context, tx gdb.TX, actor int64) error {
	rows, err := tx.Ctx(ctx).GetAll(`SELECT g.id,g.name,g.version,count(m.email_key) AS members
 FROM okwhip_amanda_groups g LEFT JOIN okwhip_amanda_group_members m ON m.group_id=g.id
 WHERE g.actor=? GROUP BY g.id ORDER BY g.id DESC`, actor)
	if err != nil {
		return err
	}
	count := -1
	for _, row := range rows {
		g := AmandaGroup{ID: row["id"].Int64(), Name: row["name"].String(), Version: row["version"].Int64(), Count: row["members"].Int()}
		if g.ID == out.GroupID {
			count = g.Count
		}
		out.Groups = append(out.Groups, g)
	}
	if out.GroupID == 0 {
		return nil
	}
	if count < 0 {
		return ErrGroupChanged
	}
	// Fail the whole write, including its version bump, on overflow.
	if count > bulkmail.MaxAmandaRecipients {
		return ErrGroupCapacity
	}
	members, err := tx.Ctx(ctx).GetAll("SELECT address FROM okwhip_amanda_group_members WHERE group_id=? ORDER BY ordinal", out.GroupID)
	if err != nil {
		return err
	}
	if len(members) != count {
		return ErrGroupChanged
	}
	for _, m := range members {
		out.Recipients = append(out.Recipients, m["address"].String())
	}
	return nil
}
