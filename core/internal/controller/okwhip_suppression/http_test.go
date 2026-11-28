package okwhip_suppression_test

import (
	"context"
	"testing"
)

func TestU1HTTPPermissionsCRUDAndNoJWTExemption(t *testing.T) {
	f := newHTTPFixture(t)
	base := "/api/okwhip/v1/suppressions/"
	endpoints := []struct{ method, path string }{{"GET", "list"}, {"POST", "add"}, {"POST", "check"}, {"POST", "remove"}, {"POST", "import_d1"}}
	for _, endpoint := range endpoints {
		for _, role := range []string{"", "readonly", "inactive"} {
			want := 401
			if role == "readonly" {
				want = 403
			}
			status, _ := f.request(t, endpoint.method, base+endpoint.path, role, map[string]interface{}{})
			if status != want {
				t.Fatalf("%s %s role=%q status=%d want=%d", endpoint.method, endpoint.path, role, status, want)
			}
		}
	}
	count, err := f.db.GetCount(context.Background(), `SELECT COUNT(*) FROM okwhip_suppressions`)
	if err != nil || count != 0 {
		t.Fatal("denied HTTP wrote suppression", count, err)
	}
	add := map[string]interface{}{"kind": "domain", "value": " BÜCHER.Example ", "reason": "manual", "source": "admin", "idempotency_key": "http-add-once"}
	status, added := f.request(t, "POST", base+"add", "admin", add)
	if status != 200 || added["success"] != true {
		t.Fatalf("admin add failed %d %+v", status, added)
	}
	id := added["data"].(map[string]interface{})["id"]
	_, retry := f.request(t, "POST", base+"add", "admin", add)
	if retry["success"] != true || retry["data"].(map[string]interface{})["id"] != id {
		t.Fatalf("HTTP idempotency failed %+v", retry)
	}
	_, checked := f.request(t, "POST", base+"check", "admin", map[string]interface{}{"recipient": "Sales@Sub.BÜCHER.Example"})
	if checked["success"] != true || checked["data"].(map[string]interface{})["suppressed"] != true {
		t.Fatal("HTTP check failed", checked)
	}
	_, page := f.request(t, "GET", base+"list?q=xn--bcher-kva.example&limit=50", "admin", nil)
	if page["success"] != true || page["data"].(map[string]interface{})["total"] != float64(1) {
		t.Fatal("HTTP list failed", page)
	}
	_, unconfirmed := f.request(t, "POST", base+"remove", "admin", map[string]interface{}{"id": id, "idempotency_key": "http-remove-once"})
	if unconfirmed["code"] != float64(1003) {
		t.Fatal("unconfirmed HTTP remove accepted", unconfirmed)
	}
	_, removed := f.request(t, "POST", base+"remove", "admin", map[string]interface{}{"id": id, "confirm": true, "idempotency_key": "http-remove-once"})
	if removed["success"] != true || removed["data"].(map[string]interface{})["removed"] != true {
		t.Fatal("confirmed HTTP remove failed", removed)
	}
	_, invalid := f.request(t, "POST", base+"add", "admin", map[string]interface{}{"kind": "email", "value": 42, "reason": "manual", "source": "admin", "idempotency_key": "http-invalid"})
	if invalid["code"] != float64(1003) {
		t.Fatal("coerced numeric JSON string accepted", invalid)
	}
	_, imported := f.request(t, "POST", base+"import_d1", "admin", map[string]interface{}{"entries": []interface{}{}, "idempotency_key": "http-import-empty"})
	if imported["success"] != true {
		t.Fatal("empty real D1 export import failed", imported)
	}
	_, secondImport := f.request(t, "POST", base+"import_d1", "admin", map[string]interface{}{"entries": []interface{}{}, "idempotency_key": "http-import-second"})
	if secondImport["code"] != float64(1003) {
		t.Fatal("second HTTP D1 import accepted", secondImport)
	}
	count, err = f.db.GetCount(context.Background(), `SELECT COUNT(*) FROM okwhip_suppression_audit`)
	if err != nil || count != 3 {
		t.Fatal("HTTP mutation/audit idempotency failed", count, err)
	}
}
