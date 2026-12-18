package middleware

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/adirkuhn/commerceos/domain/errs"
	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
)

// ErrReadOnlyRole: a customer_user (read-only by default) asked to change
// something without the rule that grants it. The detail is that rule, so
// an owner can grant it to the user's group.
var ErrReadOnlyRole = errs.NewWithCause("READ_ONLY_ROLE", "your role can only view this; an owner or admin can grant you the rule")

// PermissionChecker says whether a user holds a fine-grained rule
// ({system}.{resource}.{action}) through one of their groups.
type PermissionChecker interface {
	HasPermission(ctx context.Context, userID string, rule iamDomain.Rule) (bool, error)
}

// System names the {system} part of the rules for the routes under one
// first path segment. Namespace: the segment only groups resources
// (e.g. /pms/products), so the second segment is the resource.
type System struct {
	Name      string
	Namespace bool
}

// RouteAccess is the one table that says who may change state through
// which route. Keys are "METHOD /full/gin/path". Every write not listed
// is owner/admin only (default deny); a customer_user passes only with
// the route's rule (see Rule).
type RouteAccess struct {
	// Systems: the rule's system for each first path segment under
	// /api/v1.
	Systems map[string]System
	// Staff: writes every signed-in role may make -- warehouse work
	// (scan, pick, pack, labels from packing, goods receipt).
	Staff []string
	// Read: requests sent as POST that change nothing (e.g. a PDF bundle
	// download); every role may make them, like a GET.
	Read []string
}

// RouteKey is how RouteAccess names a route.
func RouteKey(method, path string) string { return method + " " + path }

const apiPrefix = "/api/v1/"

// Rule is the fine-grained rule that lets a customer_user make this
// write: {system}.{resource}.{action}, where the resource is the route's
// first path segment (its second under a namespace) and the action is
// create / update / delete by method, or a POST's own last segment
// (/invoices/:id/send -> send). Dashes become underscores.
func (a RouteAccess) Rule(method, path string) (iamDomain.Rule, error) {
	var segs []string
	for _, s := range strings.Split(strings.TrimPrefix(path, apiPrefix), "/") {
		if s != "" {
			segs = append(segs, s)
		}
	}
	if !strings.HasPrefix(path, apiPrefix) || len(segs) == 0 {
		return "", fmt.Errorf("route %s %s is not under %s", method, path, apiPrefix)
	}
	sys, ok := a.Systems[segs[0]]
	if !ok {
		return "", fmt.Errorf("route %s %s: no system for /%s in the route access table", method, path, segs[0])
	}
	resource := segs[0]
	resourceAt := 0
	if sys.Namespace && len(segs) > 1 && !isParam(segs[1]) {
		resource, resourceAt = segs[1], 1
	}
	var action string
	switch method {
	case http.MethodDelete:
		action = "delete"
	case http.MethodPut, http.MethodPatch:
		action = "update"
	default:
		last := segs[len(segs)-1]
		if len(segs) == resourceAt+1 || isParam(last) {
			action = "create"
		} else {
			action = last
		}
	}
	return iamDomain.Rule(sys.Name + "." + ruleWord(resource) + "." + ruleWord(action)), nil
}

func isParam(seg string) bool { return strings.HasPrefix(seg, ":") || strings.HasPrefix(seg, "*") }

func ruleWord(s string) string { return strings.ReplaceAll(s, "-", "_") }

// RoleGuard enforces RouteAccess on every route it is mounted over (the
// whole JWT-protected /api/v1). Reads (GET/HEAD) pass for every role;
// owners, admins and super_admin pass for everything; a customer_user
// passes Staff and Read routes, and any other write only while holding
// its rule. Must be placed after JWT.
func RoleGuard(access RouteAccess, perms PermissionChecker) gin.HandlerFunc {
	open := map[string]bool{}
	for _, k := range access.Staff {
		open[k] = true
	}
	for _, k := range access.Read {
		open[k] = true
	}
	return func(c *gin.Context) {
		if c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead {
			c.Next()
			return
		}
		claims := ClaimsFromGin(c)
		if claims == nil {
			Fail(c, http.StatusUnauthorized, "UNAUTHORIZED", "no claims in context")
			return
		}
		switch claims.Role {
		case RoleSuperAdmin, RoleCustomerOwner, RoleCustomerAdmin:
			c.Next()
			return
		case RoleCustomerUser:
		default:
			FailErr(c, http.StatusForbidden, "FORBIDDEN", ErrReadOnlyRole)
			return
		}
		key := RouteKey(c.Request.Method, c.FullPath())
		if open[key] {
			c.Next()
			return
		}
		rule, err := access.Rule(c.Request.Method, c.FullPath())
		if err != nil {
			// Unclassified (a test walks every route so this can't ship):
			// refuse rather than guess.
			FailErr(c, http.StatusForbidden, "FORBIDDEN", ErrReadOnlyRole)
			return
		}
		allowed, err := perms.HasPermission(c.Request.Context(), claims.UserID, rule)
		if err != nil {
			Fail(c, http.StatusInternalServerError, "INTERNAL", "permission check failed")
			return
		}
		if !allowed {
			FailErr(c, http.StatusForbidden, "FORBIDDEN", fmt.Errorf("%w: %s", ErrReadOnlyRole, rule))
			return
		}
		c.Next()
	}
}
