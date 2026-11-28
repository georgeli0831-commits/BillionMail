// Package unsubscribe_contacts applies opt-out contact state within its caller's transaction.
package unsubscribe_contacts

import (
	"context"
	"sort"
	"strings"
	"time"

	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/webhook"
	"github.com/gogf/gf/v2/database/gdb"
	"golang.org/x/net/idna"
)

// Apply requires the caller to hold the exclusive suppression gate before entry.
// A zero group means every existing membership for this exact normalized email.
func Apply(ctx context.Context, tx gdb.TX, email string, groupID int64, provenance string) error {
	var groups []int64
	if groupID > 0 {
		groups = []int64{groupID}
	}
	return ApplyGroups(ctx, tx, email, groups, 0, 0)
}

func ApplyGroups(ctx context.Context, tx gdb.TX, email string, groups []int64, templateID, taskID int64) error {
	_, err := ApplyGroupsChanged(ctx, tx, email, groups, templateID, taskID, false)
	return err
}

// ApplyGroupsChanged preserves legacy record behavior only for issuance-off callers.
func ApplyGroupsChanged(ctx context.Context, tx gdb.TX, email string, groups []int64, templateID, taskID int64, legacy bool) (bool, error) {
	targets := tx.Model("bm_contacts").Ctx(ctx)
	if legacy {
		// Issuance-off legacy routes retain the original exact-byte email selector.
		targets = targets.Where("email", email)
	} else {
		keys, err := emailKeys(email)
		if err != nil {
			return false, err
		}
		targets = targets.WhereIn("LOWER(TRIM(email))", keys)
	}
	if len(groups) > 0 {
		targets = targets.WhereIn("group_id", groups)
	}
	// Lock contacts in stable ID order, after the policy gate, including inactive rows.
	rows, err := targets.Clone().Fields("id,group_id,active").Order("id").LockUpdate().All()
	if err != nil {
		return false, err
	}
	seen := map[int64]bool{}
	changed := false
	for _, row := range rows {
		id, groupID := row["id"].Int64(), row["group_id"].Int64()
		if err := webhook.CaptureContactMutationTx(ctx, tx, tx.Model("bm_contacts").Where("id", id), 0); err != nil {
			return false, err
		}
		if _, err := tx.Exec("UPDATE bm_contacts SET active=0 WHERE id=?", id); err != nil {
			return false, err
		}
		if legacy || row["active"].Int() != 0 {
			seen[groupID] = true
		}
		if row["active"].Int() != 0 {
			changed = true
		}
	}
	// A missing membership still permits global suppression; no contact is created.
	for _, groupID := range groups {
		if legacy && groupID > 0 {
			seen[groupID] = true
		}
	}
	ordered := make([]int64, 0, len(seen))
	for groupID := range seen {
		ordered = append(ordered, groupID)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i] < ordered[j] })
	for _, groupID := range ordered {
		if _, err := tx.Model("unsubscribe_records").Ctx(ctx).InsertIgnore(gdb.Map{"email": email, "group_id": groupID, "template_id": templateID, "task_id": taskID, "unsubscribe_time": time.Now().Unix()}); err != nil {
			return false, err
		}
	}
	return changed, nil
}

func emailKeys(email string) ([]string, error) {
	key, err := suppression.Normalize("email", email)
	if err != nil {
		return nil, err
	}
	keys := []string{key}
	at := strings.LastIndexByte(key, '@')
	domain, err := idna.Lookup.ToUnicode(key[at+1:])
	if err != nil {
		return nil, err
	}
	unicodeKey := key[:at+1] + domain
	if unicodeKey != key {
		keys = append(keys, unicodeKey)
	}
	return keys, nil
}
