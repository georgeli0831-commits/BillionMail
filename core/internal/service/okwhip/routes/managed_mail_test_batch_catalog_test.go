package routes

import (
	"billionmail-core/internal/service/okwhip/authz"
	"testing"
)

func TestManagedMailTestBatchRouteRequiresAdminUI(t *testing.T) {
	catalog, err := authz.FromControllers(Controllers()...)
	if err != nil {
		t.Fatal(err)
	}
	const path = "/api/batch_mail/task/send_test_batch"
	if !catalog.Contains("POST", path) || catalog.Contains("GET", path) ||
		authz.Exempt("POST", path) || authz.LegacyExempt(path) || authz.IsReadonly("POST", path) {
		t.Fatal("test mail batch route became public or available to readonly accounts")
	}
}
