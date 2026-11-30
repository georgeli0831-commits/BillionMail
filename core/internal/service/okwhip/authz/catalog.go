// Okwhip modification, 2026-11-28: opt-in exact API role policy.
package authz

import (
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
)

type Endpoint struct{ Method, Path string }
type Catalog map[Endpoint]struct{}

func Enabled() bool { return os.Getenv("BILLIONMAIL_OKWHIP_BM4_ENABLED") == "true" }

func ReadonlyEndpoints() []Endpoint {
	return []Endpoint{{"GET", "/api/batch_mail/task/overview"}, {"GET", "/api/batch_mail/task/send_count"}, {"GET", "/api/batch_mail/api/overview_stats"}}
}

// These routes are independent of BM1 and remain protected administrator-only.
func SuppressionEndpoints() []Endpoint {
	if os.Getenv("BILLIONMAIL_OKWHIP_U1_ENABLED") != "true" {
		return nil
	}
	return []Endpoint{
		{"GET", "/api/okwhip/v1/suppressions/list"},
		{"POST", "/api/okwhip/v1/suppressions/add"},
		{"POST", "/api/okwhip/v1/suppressions/check"},
		{"POST", "/api/okwhip/v1/suppressions/remove"},
		{"POST", "/api/okwhip/v1/suppressions/import_d1"},
	}
}

// Exempt is shared by JWT and RBAC. Endpoint handlers retain their own checks.
func Exempt(method, path string) bool {
	for _, endpoint := range PublicEndpoints() {
		if endpoint == (Endpoint{method, path}) {
			return true
		}
	}
	return false
}

func PublicEndpoints() []Endpoint {
	endpoints := []Endpoint{
		{"GET", "/api/okwhip/unsubscribe"}, {"POST", "/api/okwhip/unsubscribe"},
		{"POST", "/api/login"}, {"POST", "/api/refresh-token"}, {"GET", "/api/get_validate_code"},
		{"POST", "/api/unsubscribe"}, {"POST", "/api/unsubscribe_new"}, {"POST", "/api/unsubscribe/user_group"},
		{"POST", "/api/subscribe/submit"}, {"GET", "/api/subscribe/confirm"}, {"GET", "/api/languages/get"},
		{"POST", "/api/batch_mail/api/send"}, {"POST", "/api/batch_mail/api/batch_send"},
		// Optional sign-in entry points; each handler verifies its own credential.
		{"GET", "/api/okwhip/auth/methods"}, {"POST", "/api/okwhip/auth/google/start"},
		{"GET", "/api/okwhip/auth/google/callback"}, {"POST", "/api/okwhip/auth/exchange"},
		{"GET", "/api/okwhip/auth/cf/login"}, {"GET", "/api/okwhip/auth/cf/bind"},
	}
	if os.Getenv("BILLIONMAIL_OKWHIP_BM1_ENABLED") == "true" {
		endpoints = append(endpoints, Endpoint{"POST", "/api/okwhip/v1/send_many"})
	}
	return endpoints
}

func (catalog Catalog) Contains(method, path string) bool {
	_, ok := catalog[Endpoint{method, path}]
	return ok
}
func IsReadonly(method, path string) bool {
	for _, endpoint := range ReadonlyEndpoints() {
		if endpoint == (Endpoint{method, path}) {
			return true
		}
	}
	return false
}

// FromControllers reads the same request metadata that GoFrame binds. Any new
// protected endpoint is admin-only; malformed metadata stops enabled startup.
func FromControllers(controllers ...interface{}) (Catalog, error) {
	catalog := Catalog{}
	for _, controller := range controllers {
		kind := reflect.TypeOf(controller)
		if kind == nil {
			return nil, fmt.Errorf("nil API controller")
		}
		for index := 0; index < kind.NumMethod(); index++ {
			method := kind.Method(index)
			if method.Type.NumIn() != 3 {
				return nil, fmt.Errorf("invalid API handler %s", method.Name)
			}
			request := method.Type.In(2)
			if request.Kind() != reflect.Pointer || request.Elem().Kind() != reflect.Struct {
				return nil, fmt.Errorf("invalid API request %s", method.Name)
			}
			meta, exists := request.Elem().FieldByName("Meta")
			if !exists {
				return nil, fmt.Errorf("missing API metadata %s", method.Name)
			}
			path, verbs := meta.Tag.Get("path"), meta.Tag.Get("method")
			if !strings.HasPrefix(path, "/") || strings.ContainsAny(path, "*:{}") {
				return nil, fmt.Errorf("non-exact API path for %s", method.Name)
			}
			for _, item := range strings.Split(verbs, ",") {
				verb := strings.ToUpper(strings.TrimSpace(item))
				switch verb {
				case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
				default:
					return nil, fmt.Errorf("invalid API method for %s", method.Name)
				}
				endpoint := Endpoint{verb, "/api" + path}
				if _, duplicate := catalog[endpoint]; duplicate {
					return nil, fmt.Errorf("duplicate API endpoint %s %s", verb, path)
				}
				catalog[endpoint] = struct{}{}
			}
		}
	}
	requiredEndpoints := append(PublicEndpoints(), ReadonlyEndpoints()...)
	requiredEndpoints = append(requiredEndpoints, SuppressionEndpoints()...)
	for _, required := range requiredEndpoints {
		if !catalog.Contains(required.Method, required.Path) {
			return nil, fmt.Errorf("required API endpoint absent: %s %s", required.Method, required.Path)
		}
	}
	return catalog, nil
}

func (catalog Catalog) Endpoints() []Endpoint {
	endpoints := make([]Endpoint, 0, len(catalog))
	for endpoint := range catalog {
		endpoints = append(endpoints, endpoint)
	}
	sort.Slice(endpoints, func(i, j int) bool {
		if endpoints[i].Path == endpoints[j].Path {
			return endpoints[i].Method < endpoints[j].Method
		}
		return endpoints[i].Path < endpoints[j].Path
	})
	return endpoints
}

// LegacyExempt preserves v4.9's path-only matching while BM4 is disabled.
func LegacyExempt(path string) bool {
	if path == "/api/languages/set" {
		return true
	}
	for _, endpoint := range PublicEndpoints() {
		if endpoint.Path == path {
			return true
		}
	}
	return false
}
