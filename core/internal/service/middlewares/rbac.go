package middlewares

import (
	"billionmail-core/internal/service/okwhip/authz"
	"context"
	"strings"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/text/gregex"

	"billionmail-core/internal/service/rbac"
)

// PathToRouteInfo converts path to module, action, and resource
func PathToRouteInfo(path string) (module, action, resource string) {
	// Extract module
	modules := []string{"account", "role", "permission"}
	for _, m := range modules {
		if strings.Contains(path, "/"+m+"/") || strings.HasSuffix(path, "/"+m) {
			module = m
			break
		}
	}

	// Extract action and resource
	pattern := `/api/(\w+)/(\w+)(?:/.*)?`
	match, err := gregex.MatchString(pattern, path)
	if err == nil && len(match) >= 3 {
		resource = match[1]
		actionName := match[2]

		// Map HTTP method to CRUD action if action is a standard CRUD
		switch actionName {
		case "list", "detail":
			action = "read"
		case "create":
			action = "create"
		case "update":
			action = "update"
		case "delete":
			action = "delete"
		default:
			action = actionName
		}
	}

	return
}

// RBACMiddleware handles permission verification for HTTP requests
type RBACMiddleware struct {
	PermissionService rbac.IPermission
	Catalog           authz.Catalog
}

// NewRBACMiddleware creates a new RBACMiddleware
func NewRBACMiddleware(catalogs ...authz.Catalog) *RBACMiddleware {
	catalog := authz.Catalog{}
	if len(catalogs) > 0 {
		catalog = catalogs[0]
	}
	return &RBACMiddleware{
		PermissionService: rbac.Permission(),
		Catalog:           catalog,
	}
}

// PermissionCheck checks if the current user has the required permission
func (m *RBACMiddleware) PermissionCheck(r *ghttp.Request) {
	if !authz.Enabled() {
		r.Middleware.Next()
		return
	}
	if authz.Exempt(r.Method, r.URL.Path) {
		r.Middleware.Next()
		return
	}
	deny := func() {
		r.Response.WriteHeader(403)
		r.Response.WriteJson(g.Map{"code": 403, "msg": "Insufficient permissions"})
		r.Exit()
	}
	if !m.Catalog.Contains(r.Method, r.URL.Path) {
		deny()
		return
	}
	accountID := r.GetCtxVar("accountId").Int64()
	roles := r.GetCtxVar("roles", []string{}).Strings()
	if accountID <= 0 {
		deny()
		return
	}
	if authz.HasRole(roles, "admin") {
		r.Middleware.Next()
		return
	}
	if !authz.HasRole(roles, "readonly") || !authz.IsReadonly(r.Method, r.URL.Path) {
		deny()
		return
	}
	module, action, resource := authz.Permission(authz.Endpoint{Method: r.Method, Path: r.URL.Path})
	allowed, err := m.PermissionService.Check(r.GetCtx(), accountID, module, action, resource)
	if err != nil || !allowed {
		deny()
		return
	}
	r.Middleware.Next()
}

// HasPermission checks if the current user has a specific permission
func HasPermission(ctx context.Context, module, action, resource string) bool {
	accountId := rbac.GetCurrentAccountId(ctx)
	if accountId == 0 {
		return false
	}

	// Get roles from context
	rolesVar := ctx.Value("roles")
	roles := []string{}
	if rolesVar != nil {
		roles = rolesVar.([]string)
	}

	// Check for admin role (has all permissions)
	for _, role := range roles {
		if role == "admin" {
			return true
		}
	}

	// Check specific permission
	permissionService := rbac.Permission()
	hasPermission, err := permissionService.Check(ctx, accountId, module, action, resource)
	if err != nil {
		g.Log().Error(ctx, "Permission check error:", err)
		return false
	}

	return hasPermission
}

// RequirePermission returns a middleware handler that checks for a specific permission
// RequirePermission middleware checks if user has required permission
func RequirePermission(module, action, resource string) ghttp.HandlerFunc {
	return func(r *ghttp.Request) {
		if !HasPermission(r.GetCtx(), module, action, resource) {
			r.Response.WriteJson(g.Map{
				"code": 403,
				"msg":  "Insufficient permissions",
			})
			r.Exit()
			return
		}
		r.Middleware.Next()
	}
}
