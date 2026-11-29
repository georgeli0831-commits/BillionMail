// Package console holds the application operations shared by trusted UI and
// verified MCP adapters. SQL, policy validation and authorization live here.
package console

import (
	"billionmail-core/internal/service/okwhip/authz"
	"context"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

type Service struct{ DB gdb.DB }

func New(db gdb.DB) *Service { return &Service{DB: db} }

// UIPrincipal reads the authenticated server context, never business JSON.
func UIPrincipal(ctx context.Context) authz.Principal {
	principal := authz.Principal{Channel: "ui"}
	if request := g.RequestFromCtx(ctx); request != nil {
		principal.AccountID = request.GetCtxVar("accountId").Int64()
	}
	return principal
}

func (s *Service) authorize(ctx context.Context, principal authz.Principal, action authz.Action) error {
	if s == nil || s.DB == nil {
		return authz.ErrActionDenied
	}
	return authz.Authorize(ctx, s.DB, principal, action)
}
