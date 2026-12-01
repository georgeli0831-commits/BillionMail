package routes

import (
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"billionmail-core/internal/service/middlewares"
	"billionmail-core/internal/service/okwhip/authz"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

// This inventory comes from the API-group bindings at merged BM1 81b17033,
// independently of the Controllers helper, plus the permanent U2 consumer.
// Root campaign/proxy handlers
// and the disabled account/role/permission controllers are not API additions.
var baselineControllerPackages = []string{
	"rbac", "domains", "mail_boxes", "overview", "dockerapi", "contact",
	"email_template", "batch_mail", "files", "abnormal_recipient", "languages",
	"mail_services", "relay", "settings", "subscribe_list", "operation_log",
	"askai", "tags", "okwhip_unsubscribe",
	// Okwhip modification, 2026-11-30: optional sign-in entry points.
	"okwhip_auth",
	// Okwhip modification, 2026-12-01: HTTPS email provider settings.
	"okwhip_mail_provider",
	// Okwhip modification, 2026-12-01: customer data audit (admin only).
	"okwhip_customer_audit",
}

func TestCatalogMatchesActualBoundRoutes(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "false")
	t.Setenv("BILLIONMAIL_OKWHIP_U2_ENABLED", "false")
	for _, bm1 := range []bool{false, true} {
		for _, bm4 := range []bool{false, true} {
			t.Run(fmt.Sprintf("BM1=%t/BM4=%t", bm1, bm4), func(t *testing.T) {
				t.Setenv("BILLIONMAIL_OKWHIP_BM1_ENABLED", strconv.FormatBool(bm1))
				t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", strconv.FormatBool(bm4))
				controllers := Controllers()
				assertBaselineControllers(t, controllers, bm1, false)
				catalog, err := authz.FromControllers(controllers...)
				if err != nil {
					t.Fatal(err)
				}
				server := catalogServer(t)
				server.Group("/api", func(group *ghttp.RouterGroup) { group.Bind(controllers...) })
				startCatalogServer(t, server)
				bound := authz.Catalog{}
				for _, route := range server.GetRoutes() {
					if !route.IsServiceHandler {
						continue
					}
					endpoint := authz.Endpoint{Method: route.Method, Path: route.Route}
					if _, duplicate := bound[endpoint]; duplicate {
						t.Fatalf("duplicate actual service route: %+v", endpoint)
					}
					bound[endpoint] = struct{}{}
				}
				// Approved API request metadata declares 204 legacy endpoints plus
				// the two permanent U2 methods and four protected local AI operations;
				// BM1 adds exactly send_many.
				wantCount := baselineAPIEndpointCount
				if bm1 {
					wantCount++
				}
				if len(bound) != wantCount || len(catalog) != wantCount {
					t.Fatalf("API route count changed: bound=%d catalog=%d want=%d", len(bound), len(catalog), wantCount)
				}
				if !reflect.DeepEqual(bound.Endpoints(), catalog.Endpoints()) {
					t.Fatalf("actual bindings and catalog differ:\nbound=%v\ncatalog=%v", bound.Endpoints(), catalog.Endpoints())
				}
				assertPolicyClassification(t, catalog, bm1, bm4)
			})
		}
	}
}

func assertBaselineControllers(t *testing.T, controllers []interface{}, bm1, u1 bool) {
	t.Helper()
	want := append([]string{}, baselineControllerPackages...)
	if bm1 {
		want = append(want, "okwhip")
	}
	if u1 {
		want = append(want, "okwhip_suppression")
	}
	got := make([]string, 0, len(controllers))
	for _, controller := range controllers {
		kind := reflect.TypeOf(controller)
		if kind.Kind() != reflect.Pointer || kind.Elem().Name() != "ControllerV1" {
			t.Fatalf("unexpected controller identity: %v", kind)
		}
		const prefix = "billionmail-core/internal/controller/"
		if !strings.HasPrefix(kind.Elem().PkgPath(), prefix) {
			t.Fatalf("controller outside the original API inventory: %v", kind)
		}
		got = append(got, strings.TrimPrefix(kind.Elem().PkgPath(), prefix))
	}
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("API controller inventory changed: got=%v want=%v", got, want)
	}
}

func assertPolicyClassification(t *testing.T, catalog authz.Catalog, bm1, bm4 bool) {
	t.Helper()
	assertLocalAIProtectedRoutes(t, catalog)
	wantReadonly := []authz.Endpoint{
		{Method: "GET", Path: "/api/batch_mail/task/overview"},
		{Method: "GET", Path: "/api/batch_mail/task/send_count"},
		{Method: "GET", Path: "/api/batch_mail/api/overview_stats"},
	}
	if !reflect.DeepEqual(authz.ReadonlyEndpoints(), wantReadonly) {
		t.Fatalf("readonly scope differs from the approved three endpoints: %v", authz.ReadonlyEndpoints())
	}
	for _, endpoint := range wantReadonly {
		if !catalog.Contains(endpoint.Method, endpoint.Path) || !authz.IsReadonly(endpoint.Method, endpoint.Path) || authz.Exempt(endpoint.Method, endpoint.Path) {
			t.Fatalf("readonly endpoint misclassified: %+v", endpoint)
		}
		if authz.IsReadonly("POST", endpoint.Path) {
			t.Fatalf("wrong-method readonly permission: %+v", endpoint)
		}
	}
	for _, endpoint := range authz.PublicEndpoints() {
		if !catalog.Contains(endpoint.Method, endpoint.Path) || !authz.Exempt(endpoint.Method, endpoint.Path) {
			t.Fatalf("exemption has no exact actual route: %+v", endpoint)
		}
		// The permanent consumer intentionally permits both GET and POST;
		// every other public path retains its original single-method policy.
		if endpoint.Path == "/api/okwhip/unsubscribe" {
			assertPublicUnsubscribeRoute(t, catalog)
		} else {
			wrongMethod := "GET"
			if endpoint.Method == wrongMethod {
				wrongMethod = "POST"
			}
			if authz.Exempt(wrongMethod, endpoint.Path) {
				t.Fatalf("wrong-method exemption: %+v", endpoint)
			}
		}
		if authz.Exempt(endpoint.Method, endpoint.Path+"/extra") {
			t.Fatalf("non-exact exemption: %+v", endpoint)
		}
	}
	const many = "/api/okwhip/v1/send_many"
	if catalog.Contains("POST", many) != bm1 || authz.Exempt("POST", many) != bm1 || authz.LegacyExempt(many) != bm1 {
		t.Fatal("BM1-off route or exemption was retained")
	}
	const language = "/api/languages/set"
	if !catalog.Contains("POST", language) || authz.Exempt("POST", language) || authz.IsReadonly("POST", language) {
		t.Fatal("language setting must be a protected non-readonly catalog entry")
	}
	publicLanguage := authz.Exempt("POST", language)
	if !bm4 {
		publicLanguage = authz.LegacyExempt(language)
	}
	if publicLanguage != !bm4 || authz.Enabled() != bm4 {
		t.Fatal("BM4 language/default activation contract differs")
	}
	for _, endpoint := range []authz.Endpoint{{Method: "GET", Path: "/api/not-registered"}, {Method: "GET", Path: "/api/login"}} {
		if catalog.Contains(endpoint.Method, endpoint.Path) || authz.Exempt(endpoint.Method, endpoint.Path) || authz.IsReadonly(endpoint.Method, endpoint.Path) {
			t.Fatalf("unknown/wrong-method entry obtained a classification: %+v", endpoint)
		}
	}
}

// Inert late-bound handlers isolate catalog enforcement from business logic.
// Full JWT and real aggregate-handler execution are covered by the PG suite.
func TestEnabledCatalogDeniesLateRoutesBeforeAdminBypass(t *testing.T) {
	for _, bm1 := range []bool{false, true} {
		for _, bm4 := range []bool{false, true} {
			t.Run(fmt.Sprintf("BM1=%t/BM4=%t", bm1, bm4), func(t *testing.T) {
				t.Setenv("BILLIONMAIL_OKWHIP_BM1_ENABLED", strconv.FormatBool(bm1))
				t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", strconv.FormatBool(bm4))
				catalog, err := authz.FromControllers(Controllers()...)
				if err != nil {
					t.Fatal(err)
				}
				var hits atomic.Int32
				server := catalogServer(t)
				server.Group("/api", func(group *ghttp.RouterGroup) {
					group.Middleware(func(r *ghttp.Request) {
						r.SetCtxVar("accountId", int64(1))
						r.SetCtxVar("roles", []string{"admin"})
						r.Middleware.Next()
					}, middlewares.NewRBACMiddleware(catalog).PermissionCheck)
					for _, path := range []string{"/not-registered", "/login", "/languages/get/extra", "/okwhip/unsubscribe/extra"} {
						group.GET(path, func(r *ghttp.Request) { hits.Add(1); r.Response.Write("inert fixture") })
					}
				})
				startCatalogServer(t, server)
				client := &http.Client{Timeout: 5 * time.Second}
				for _, path := range []string{"/not-registered", "/login", "/languages/get/extra", "/okwhip/unsubscribe/extra"} {
					response, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/api%s", server.GetListenedPort(), path))
					if err != nil {
						t.Fatal(err)
					}
					_ = response.Body.Close()
					want := http.StatusOK
					if bm4 {
						want = http.StatusForbidden
					}
					if response.StatusCode != want {
						t.Fatalf("%s status=%d want=%d", path, response.StatusCode, want)
					}
				}
				if bm4 && hits.Load() != 0 {
					t.Fatal("denied route executed a handler")
				}
			})
		}
	}
}

func catalogServer(t *testing.T) *ghttp.Server {
	t.Helper()
	server := g.Server("bm4-catalog-" + strings.ReplaceAll(t.Name(), "/", "-"))
	server.SetAddr("127.0.0.1:0")
	server.SetDumpRouterMap(false)
	return server
}

func startCatalogServer(t *testing.T, server *ghttp.Server) {
	t.Helper()
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Shutdown() })
}
