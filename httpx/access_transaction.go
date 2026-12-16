package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/repository"
)

var errAccessTransactionResponse = errors.New("access transaction handler returned an error response")

// AccessTransactionManager is the persistence boundary used by HTTP access
// middleware. Implementations own transaction creation, database-local RLS
// settings, and transaction propagation through context.
type AccessTransactionManager interface {
	WithinAccessTransaction(context.Context, map[string]string, func(context.Context) error) error
}

// AccessTransactionMiddleware binds verified authorization context to the
// PostgreSQL transaction used by repositories and database RLS policies.
func AccessTransactionMiddleware(transactions AccessTransactionManager) CRUDRouteMiddleware {
	return func(next gin.HandlerFunc) gin.HandlerFunc {
		return func(c *gin.Context) {
			if transactions == nil {
				WriteError(c, baseerrors.New(baseerrors.KindInternal, "access transaction manager is required", nil), nil)
				return
			}
			access, ok := repository.EffectiveAccessFromContext(c.Request.Context())
			permission := repository.AuthorizedPermissionFromContext(c.Request.Context())
			if !ok || access.TenantID == "" || access.SubjectID == "" || permission == "" || access.AuthorizationVersion <= 0 || access.HierarchyVersion <= 0 {
				WriteError(c, baseerrors.New(baseerrors.KindForbidden, "verified scoped access is required", nil), nil)
				return
			}
			grants, err := json.Marshal(access.Grants)
			if err != nil {
				WriteError(c, baseerrors.New(baseerrors.KindInternal, "encode scoped access", err), nil)
				return
			}

			settings := map[string]string{
				"app.tenant_id":             access.TenantID,
				"app.principal_id":          access.SubjectID,
				"app.permission":            permission,
				"app.authorization_version": fmt.Sprintf("%d", access.AuthorizationVersion),
				"app.hierarchy_version":     fmt.Sprintf("%d", access.HierarchyVersion),
				"app.access_grants":         string(grants),
			}
			err = transactions.WithinAccessTransaction(c.Request.Context(), settings, func(ctx context.Context) error {
				c.Request = c.Request.WithContext(ctx)
				next(c)
				if c.Writer.Status() >= http.StatusBadRequest {
					return errAccessTransactionResponse
				}
				return nil
			})
			if err != nil && !errors.Is(err, errAccessTransactionResponse) && !c.Writer.Written() {
				WriteError(c, baseerrors.New(baseerrors.KindInternal, "scoped database transaction failed", err), nil)
			}
		}
	}
}

// ScopedCRUDRouteMiddlewares applies standard permission checks outside the
// RLS transaction so the exact authorized action is available to PostgreSQL.
func ScopedCRUDRouteMiddlewares(transactions AccessTransactionManager, module, resource string) CRUDRouteMiddlewares {
	permissions := StandardCRUDRouteMiddlewares(module, resource)
	tx := AccessTransactionMiddleware(transactions)
	compose := func(permission CRUDRouteMiddleware) CRUDRouteMiddleware {
		return func(next gin.HandlerFunc) gin.HandlerFunc { return permission(tx(next)) }
	}
	return CRUDRouteMiddlewares{
		Create: compose(permissions.Create), List: compose(permissions.List), GetByID: compose(permissions.GetByID),
		Update: compose(permissions.Update), Patch: compose(permissions.Patch), Delete: compose(permissions.Delete),
		Archive: compose(permissions.Archive), Restore: compose(permissions.Restore),
	}
}
