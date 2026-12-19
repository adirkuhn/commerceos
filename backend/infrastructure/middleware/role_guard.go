package middleware

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/gin-gonic/gin"

	"github.com/adirkuhn/commerceos/domain/errs"
	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	"github.com/adirkuhn/commerceos/internal/tenant"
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
// the route's rule (see Rules).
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
	// Named gives a route its rule where the one derived from its path
	// (see Rules) is wrong.
	Named map[string]iamDomain.Rule
	// Collections: POST routes that add a record to a sub-collection the
	// API does not list (no GET), so its last segment is a noun, not the
	// change: create, as on a listed collection (#224:
	// POST /pms/products/:id/variants -> pms.product_variants.create).
	Collections []string
	// ByParam: routes whose path parameter picks the change
	// (/bulk/:action): the rule comes from that parameter's value.
	ByParam map[string]ParamRules
	// UseCaseRules are rules a use case checks itself, beyond the route
	// (e.g. a refund while packing): grantable like the route rules.
	UseCaseRules []iamDomain.Rule
	// Includes: a rule that also allows other routes, the sub-steps of the
	// one action an owner grants it for (#222) -- e.g. creating a product
	// also creates its first variant and SKU. Such a route then accepts
	// its own rule or an including one. Each inclusion is a reviewed grant:
	// the rules snapshot lists it.
	Includes map[iamDomain.Rule][]string
	// OwnRecordOnly: included routes that address a record by a path
	// parameter (#231). The guard can't tell whether that record is the
	// one the user's own action made, so a request let through only by an
	// including rule carries tenant.WithOwnRecordsOnly, and the route's
	// use case refuses a record the caller didn't make. An inclusion on a
	// route with a path parameter must be listed here, with a test proving
	// its use case checks it (cmd/api TestRouteRulesNeverWiden).
	OwnRecordOnly []string
	// OwnRecordUnless: routes that also change a record the request names
	// in its body, not its path -- POST /sales-orders with a draft_id
	// removes that draft (#231 follow-up). A customer_user let through by
	// the route's rule but holding none of the listed rules (the record's
	// own) carries tenant.WithOwnRecordsOnly, and the use case refuses a
	// record the caller didn't make.
	OwnRecordUnless map[string][]iamDomain.Rule
	// OwnerOnly: writes behind a fixed owner/admin role gate
	// (RequireRole / RequireRoleForWrites on their group, or a check in
	// their handler) -- settings, the ledger, the journal, ... No rule
	// gets a customer_user past the gate, so the catalogue offers none for
	// them and the guard turns a customer_user away there as the gate
	// would (#231 follow-up). An entry is a route ("METHOD /api/v1/path")
	// or a path ("/api/v1/settings": every write at or under it). cmd/api
	// TestOwnerOnlyIsEveryFixedRoleGate keeps it equal to the gates.
	OwnerOnly []string
	// SuperAdminOnly: writes only the platform's super admin may make
	// (the scheduler, dead letters): behind RequireRole(RoleSuperAdmin),
	// or a tenant.IsSuperAdmin check in their handler or use case. Not
	// even an owner gets past, so to the guard they are owner-only too
	// (IsOwnerOnly). Entries as for OwnerOnly; a route is in one list
	// only. cmd/api TestOwnerOnlyIsEveryFixedRoleGate keeps it equal to
	// the gates and checks (#244).
	SuperAdminOnly []string
}

// IsOwnerOnly: the write is in OwnerOnly or SuperAdminOnly -- no rule
// gets a customer_user there. Reads are never owner-only here.
func (a RouteAccess) IsOwnerOnly(method, path string) bool {
	return listed(a.OwnerOnly, method, path) || listed(a.SuperAdminOnly, method, path)
}

// IsSuperAdminOnly: the write is in SuperAdminOnly.
func (a RouteAccess) IsSuperAdminOnly(method, path string) bool {
	return listed(a.SuperAdminOnly, method, path)
}

// listed: a write named by one of entries, a route ("METHOD /path") or a
// path covering every write at or under it.
func listed(entries []string, method, path string) bool {
	if method == http.MethodGet || method == http.MethodHead {
		return false
	}
	key := RouteKey(method, path)
	for _, entry := range entries {
		if strings.Contains(entry, " ") {
			if entry == key {
				return true
			}
			continue
		}
		if path == entry || strings.HasPrefix(path, entry+"/") {
			return true
		}
	}
	return false
}

// ParamRules is the rule of each value of a route's path parameter;
// any other value is refused.
type ParamRules struct {
	Param string
	Rules map[string]iamDomain.Rule
}

// RouteKey is how RouteAccess names a route.
func RouteKey(method, path string) string { return method + " " + path }

const apiPrefix = "/api/v1/"

// bulkSegment groups the many-records variant of an action
// (/invoices/bulk/send): the same change on the same kind of record as
// the single one, so the same rule.
const bulkSegment = "bulk"

// Rules gives every write route its rule (#208: one kind of change on one
// kind of record): {system}.{resource}.{action}.
//
// The resource is the route's last record or collection: its non-parameter
// segments after the namespace, each one followed by an id in singular
// (/customers/:id/shipping-addresses/:addressId ->
// customer_shipping_addresses; a bulk segment is skipped). The action is
// delete for DELETE, update for PUT/PATCH, and for POST create on a
// collection -- a path also addressed as path/:id..., or a record's
// sub-collection with a GET (GET /customers/:id/notes) -- or else the
// POST's own last segment (/invoices/:id/send -> invoices, send). Dashes
// become underscores. RouteAccess.Named overrides the derived rule of a
// route; RouteAccess.ByParam routes get theirs from the guard per request.
//
// Routes outside /api/v1, reads, and routes whose first segment has no
// system get no rule (the guard refuses an unclassified write).
func (a RouteAccess) Rules(routes gin.RoutesInfo) map[string]iamDomain.Rule {
	collection := map[string]bool{}
	for _, rt := range routes {
		segs := strings.Split(rt.Path, "/")
		for i := 1; i < len(segs); i++ {
			if isParam(segs[i]) && !isParam(segs[i-1]) {
				// path/:id/... addresses one record of path.
				collection[strings.Join(segs[:i], "/")] = true
			}
		}
		parent, _ := splitLast(rt.Path)
		if _, owner := splitLast(parent); rt.Method == http.MethodGet && isParam(owner) {
			// A record's listed sub-collection (GET /customers/:id/notes);
			// a GET right under a collection may be a preview of an
			// action instead (/customers/company-names-from-billing).
			collection[rt.Path] = true
		}
	}
	for _, key := range a.Collections {
		if method, path, ok := strings.Cut(key, " "); ok && method == http.MethodPost {
			collection[path] = true
		}
	}
	out := map[string]iamDomain.Rule{}
	for _, rt := range routes {
		if rt.Method == http.MethodGet || rt.Method == http.MethodHead || !strings.HasPrefix(rt.Path, apiPrefix) {
			continue
		}
		key := RouteKey(rt.Method, rt.Path)
		if _, ok := a.ByParam[key]; ok {
			continue
		}
		if rule, ok := a.Named[key]; ok {
			out[key] = rule
			continue
		}
		if rule, ok := a.derive(rt.Method, rt.Path, collection); ok {
			out[key] = rule
		}
	}
	return out
}

func (a RouteAccess) derive(method, path string, collection map[string]bool) (iamDomain.Rule, bool) {
	segs := strings.Split(strings.TrimPrefix(path, apiPrefix), "/")
	sys, ok := a.Systems[segs[0]]
	if !ok {
		return "", false
	}
	body := segs
	if sys.Namespace && len(segs) > 1 && !isParam(segs[1]) {
		body = segs[1:]
	}
	body = slices.DeleteFunc(slices.Clone(body), func(s string) bool { return s == bulkSegment || s == "" })
	var action string
	switch method {
	case http.MethodDelete:
		action = "delete"
	case http.MethodPut, http.MethodPatch:
		action = "update"
	default:
		last := body[len(body)-1]
		if isParam(last) || len(body) == 1 || collection[path] {
			action = "create"
		} else {
			action, body = last, body[:len(body)-1]
		}
	}
	return iamDomain.Rule(sys.Name + "." + resourceName(body) + "." + ruleWord(action)), true
}

// resourceName joins a path's non-parameter segments: a segment followed
// by an id names one record of it (singular), the last one stays as is.
func resourceName(body []string) string {
	var words []string
	for i, s := range body {
		if isParam(s) {
			continue
		}
		last := true
		for _, rest := range body[i+1:] {
			if !isParam(rest) {
				last = false
				break
			}
		}
		if !last && i+1 < len(body) && isParam(body[i+1]) {
			s = Singular(s)
		}
		words = append(words, ruleWord(s))
	}
	return strings.Join(words, "_")
}

// Singular is the one-record form of a collection's path segment, for
// the plurals the API's paths use.
func Singular(s string) string {
	switch {
	case strings.HasSuffix(s, "series"), strings.HasSuffix(s, "ss"):
		return s
	case strings.HasSuffix(s, "ies"):
		return strings.TrimSuffix(s, "ies") + "y"
	case strings.HasSuffix(s, "sses"), strings.HasSuffix(s, "ches"), strings.HasSuffix(s, "shes"),
		strings.HasSuffix(s, "xes"), strings.HasSuffix(s, "uses"):
		return strings.TrimSuffix(s, "es")
	case strings.HasSuffix(s, "s"):
		return strings.TrimSuffix(s, "s")
	}
	return s
}

func splitLast(path string) (string, string) {
	i := strings.LastIndex(path, "/")
	if i < 0 {
		return "", path
	}
	return path[:i], path[i+1:]
}

func isParam(seg string) bool { return strings.HasPrefix(seg, ":") || strings.HasPrefix(seg, "*") }

func ruleWord(s string) string { return strings.ReplaceAll(s, "-", "_") }

// RoleGuard enforces RouteAccess on every route it is mounted over (the
// whole JWT-protected /api/v1). Mount Handler before the routes, then
// Load the registered routes once they are all there.
type RoleGuard struct {
	access RouteAccess
	perms  PermissionChecker
	open   map[string]bool
	loaded atomic.Pointer[loadedRules]
}

type loadedRules struct {
	byRoute    map[string]iamDomain.Rule
	byParam    map[string]ParamRules
	includedBy map[string][]iamDomain.Rule
	catalogue  []iamDomain.RuleInfo
	ownerOnly  []iamDomain.Rule
}

func NewRoleGuard(access RouteAccess, perms PermissionChecker) *RoleGuard {
	open := map[string]bool{}
	for _, k := range access.Staff {
		open[k] = true
	}
	for _, k := range access.Read {
		open[k] = true
	}
	g := &RoleGuard{access: access, perms: perms, open: open}
	g.loaded.Store(&loadedRules{byRoute: map[string]iamDomain.Rule{}})
	return g
}

// Load works out the rule of every registered write route (RouteAccess.Rules).
func (g *RoleGuard) Load(routes gin.RoutesInfo) {
	rules := g.access.Rules(routes)
	for k := range g.open {
		delete(rules, k)
	}
	registered := map[string]bool{}
	for _, rt := range routes {
		registered[RouteKey(rt.Method, rt.Path)] = true
	}
	byParam := map[string]ParamRules{}
	for key, pr := range g.access.ByParam {
		if registered[key] {
			byParam[key] = pr
		}
	}
	includedBy := g.access.IncludedBy()
	// The catalogue offers no rule for an owner-only route: it would grant
	// nothing there.
	offered, offeredByParam := map[string]iamDomain.Rule{}, map[string]ParamRules{}
	for key, rule := range rules {
		if method, path, _ := strings.Cut(key, " "); !g.access.IsOwnerOnly(method, path) {
			offered[key] = rule
		}
	}
	for key, pr := range byParam {
		if method, path, _ := strings.Cut(key, " "); !g.access.IsOwnerOnly(method, path) {
			offeredByParam[key] = pr
		}
	}
	offeredRules := catalogue(offered, offeredByParam, includedBy, g.access.UseCaseRules)
	g.loaded.Store(&loadedRules{byRoute: rules, byParam: byParam, includedBy: includedBy,
		catalogue: offeredRules, ownerOnly: ownerOnlyRules(rules, byParam, includedBy, offeredRules)})
}

// ownerOnlyRules: the rules the guard derives that the catalogue leaves
// out, because every write they allow is owner-only, sorted.
func ownerOnlyRules(rules map[string]iamDomain.Rule, byParam map[string]ParamRules, includedBy map[string][]iamDomain.Rule, offered []iamDomain.RuleInfo) []iamDomain.Rule {
	left := map[iamDomain.Rule]bool{}
	for key, rule := range rules {
		left[rule] = true
		for _, incl := range includedBy[key] {
			left[incl] = true
		}
	}
	for _, pr := range byParam {
		for _, rule := range pr.Rules {
			left[rule] = true
		}
	}
	for _, info := range offered {
		delete(left, info.Rule)
	}
	out := make([]iamDomain.Rule, 0, len(left))
	for rule := range left {
		out = append(out, rule)
	}
	slices.Sort(out)
	return out
}

// IncludedBy turns Includes around: for each route, the rules that
// include it, sorted.
func (a RouteAccess) IncludedBy() map[string][]iamDomain.Rule {
	out := map[string][]iamDomain.Rule{}
	for rule, keys := range a.Includes {
		for _, key := range keys {
			out[key] = append(out[key], rule)
		}
	}
	for _, rules := range out {
		slices.Sort(rules)
	}
	return out
}

// Including is the rules that also allow this route (RouteAccess.Includes).
func (g *RoleGuard) Including(method, path string) []iamDomain.Rule {
	return g.loaded.Load().includedBy[RouteKey(method, path)]
}

// Rule is the rule that lets a customer_user make this write; false when
// the route is open to every role or unclassified. param reads a path
// parameter of the request (for ByParam routes).
func (g *RoleGuard) Rule(method, path string, param func(string) string) (iamDomain.Rule, bool) {
	key := RouteKey(method, path)
	loaded := g.loaded.Load()
	if pr, ok := loaded.byParam[key]; ok {
		rule, ok := pr.Rules[param(pr.Param)]
		return rule, ok
	}
	rule, ok := loaded.byRoute[key]
	return rule, ok
}

// Catalogue lists every rule an owner can grant -- exactly the rules the
// guard checks, plus the use cases' own -- each with the writes it
// allows, sorted by rule.
func (g *RoleGuard) Catalogue() []iamDomain.RuleInfo { return g.loaded.Load().catalogue }

// OwnerOnlyRules lists the rules the catalogue leaves out because only
// owners and admins may make the writes they name (RouteAccess.OwnerOnly):
// an old grant of one grants nothing, and the Users page says why.
func (g *RoleGuard) OwnerOnlyRules() []iamDomain.Rule { return g.loaded.Load().ownerOnly }

func catalogue(rules map[string]iamDomain.Rule, byParam map[string]ParamRules, includedBy map[string][]iamDomain.Rule, useCaseRules []iamDomain.Rule) []iamDomain.RuleInfo {
	byRule := map[iamDomain.Rule][]string{}
	for key, rule := range rules {
		byRule[rule] = append(byRule[rule], key)
	}
	for key, including := range includedBy {
		if _, guarded := rules[key]; !guarded {
			continue
		}
		for _, rule := range including {
			byRule[rule] = append(byRule[rule], key)
		}
	}
	for key, pr := range byParam {
		for value, rule := range pr.Rules {
			byRule[rule] = append(byRule[rule], fmt.Sprintf("%s (%s=%s)", key, pr.Param, value))
		}
	}
	for _, rule := range useCaseRules {
		if _, ok := byRule[rule]; !ok {
			byRule[rule] = []string{}
		}
	}
	out := make([]iamDomain.RuleInfo, 0, len(byRule))
	for rule, keys := range byRule {
		slices.Sort(keys)
		out = append(out, iamDomain.RuleInfo{Rule: rule, Routes: keys})
	}
	slices.SortFunc(out, func(a, b iamDomain.RuleInfo) int { return strings.Compare(string(a.Rule), string(b.Rule)) })
	return out
}

// Handler: reads (GET/HEAD) pass for every role; owners, admins and
// super_admin pass for everything; a customer_user passes Staff and Read
// routes, and any other write only while holding its rule or a rule that
// includes the route (RouteAccess.Includes). Must be placed after JWT.
func (g *RoleGuard) Handler() gin.HandlerFunc {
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
		if g.access.IsOwnerOnly(c.Request.Method, c.FullPath()) {
			// The fixed role gate's own answer: no rule gets past it.
			Fail(c, http.StatusForbidden, "FORBIDDEN", "insufficient role")
			return
		}
		if g.open[RouteKey(c.Request.Method, c.FullPath())] {
			c.Next()
			return
		}
		rule, ok := g.Rule(c.Request.Method, c.FullPath(), c.Param)
		if !ok {
			// Unclassified (a test walks every route so this can't ship):
			// refuse rather than guess.
			FailErr(c, http.StatusForbidden, "FORBIDDEN", ErrReadOnlyRole)
			return
		}
		ctx := c.Request.Context()
		allowed, err := g.perms.HasPermission(ctx, claims.UserID, rule)
		if err == nil && !allowed {
			// Only through an including rule: the use case lets the
			// caller change only their own records (#231).
			if allowed, err = g.holdsAny(ctx, claims.UserID, g.Including(c.Request.Method, c.FullPath())); allowed {
				c.Request = c.Request.WithContext(tenant.WithOwnRecordsOnly(ctx))
			}
		}
		if err != nil {
			Fail(c, http.StatusInternalServerError, "INTERNAL", "permission check failed")
			return
		}
		if !allowed {
			FailErr(c, http.StatusForbidden, "FORBIDDEN", fmt.Errorf("%w: %s", ErrReadOnlyRole, rule))
			return
		}
		if anyRecord, ok := g.access.OwnRecordUnless[RouteKey(c.Request.Method, c.FullPath())]; ok && !tenant.OwnRecordsOnly(c.Request.Context()) {
			held, err := g.holdsAny(ctx, claims.UserID, anyRecord)
			if err != nil {
				Fail(c, http.StatusInternalServerError, "INTERNAL", "permission check failed")
				return
			}
			if !held {
				c.Request = c.Request.WithContext(tenant.WithOwnRecordsOnly(c.Request.Context()))
			}
		}
		c.Next()
	}
}

// holdsAny: whether the user holds one of rules, asked in order.
func (g *RoleGuard) holdsAny(ctx context.Context, userID string, rules []iamDomain.Rule) (bool, error) {
	for _, rule := range rules {
		ok, err := g.perms.HasPermission(ctx, userID, rule)
		if err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}
