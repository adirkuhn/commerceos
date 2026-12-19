package main

import (
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata/route_rules.golden from the router")

const routeRulesGolden = "testdata/route_rules.golden"

// routeRulesSnapshot is one line per write route the API registers:
// "METHOD /path -> what lets a customer_user make it" -- the rule, or
// staff / read (open to every role) or public (outside the JWT). A route
// that rules include (routeAccess.Includes, #222) ends in
// "(also <rule>, ...)", and with ", own records only" when the including
// rules reach only the caller's own records there (#231).
func routeRulesSnapshot(t *testing.T) string {
	t.Helper()
	r := testRouter(t)
	staff := asSet(routeAccess.Staff)
	read := asSet(routeAccess.Read)
	public := asSet(publicWrites)
	rules := routeAccess.Rules(r.Routes())
	includedBy := routeAccess.IncludedBy()
	ownOnly := asSet(routeAccess.OwnRecordOnly)
	var lines []string
	for _, rt := range r.Routes() {
		if !isWrite(rt.Method) {
			continue
		}
		key := middleware.RouteKey(rt.Method, rt.Path)
		if pr, ok := routeAccess.ByParam[key]; ok {
			for value, rule := range pr.Rules {
				lines = append(lines, fmt.Sprintf("%s (%s=%s) -> %s", key, pr.Param, value, rule))
			}
			continue
		}
		var what string
		switch {
		case staff[key]:
			what = "staff"
		case read[key]:
			what = "read"
		case public[key]:
			what = "public"
		default:
			rule, ok := rules[key]
			assert.True(t, ok, "%s has no rule: give its first path segment a system in route_access.go", key)
			what = string(rule)
			if incl := includedBy[key]; len(incl) > 0 {
				names := make([]string, len(incl))
				for i, r := range incl {
					names[i] = string(r)
				}
				if ownOnly[key] {
					names = append(names, ownRecordsOnly)
				}
				what += " (also " + strings.Join(names, ", ") + ")"
			}
		}
		lines = append(lines, fmt.Sprintf("%s -> %s", key, what))
	}
	slices.SortFunc(lines, func(a, b string) int {
		// By path, then method, so a record's routes stay together.
		pa, pb := strings.SplitN(a, " ", 2)[1], strings.SplitN(b, " ", 2)[1]
		if c := strings.Compare(pa, pb); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	return strings.Join(lines, "\n") + "\n"
}

// TestRouteRulesGolden: the rule of every write route is in
// testdata/route_rules.golden, so any change to who may write what shows
// in review. After a deliberate change: go test ./cmd/api -run
// TestRouteRulesGolden -update.
func TestRouteRulesGolden(t *testing.T) {
	got := routeRulesSnapshot(t)
	if *updateGolden {
		require.NoError(t, os.WriteFile(filepath.FromSlash(routeRulesGolden), []byte(got), 0o644))
	}
	want, err := os.ReadFile(filepath.FromSlash(routeRulesGolden))
	require.NoError(t, err)
	assert.Equal(t, string(want), got, "route rules changed: review the diff, then run with -update")
}

// route_rules_before_208.golden is the snapshot of the rules before #208
// split them by record: the rules owners granted until then meant these
// routes. Never regenerate it.
const routeRulesBefore208 = "testdata/route_rules_before_208.golden"

// renameMigrations copy the grants of renamed rules: #208's, and #224's
// (sub-collection creates named <parent>_<child>.create, bulk delete under
// the delete rule).
var renameMigrations = []string{
	"../../infrastructure/db/migrations/20261219160000_fine_permission_rules.sql",
	"../../infrastructure/db/migrations/20261219200000_rule_names_end_in_a_change.sql",
}

// bulkOfSameChange: routes that make, for many records at once, the same
// change as a rule that existed before #208 -- now under that rule.
var bulkOfSameChange = map[string]bool{
	"POST /api/v1/incoming-documents/bulk/:action": true,
	"POST /api/v1/sent-emails/bulk-delete":         true,
}

// singleOfBulk: the one-record route of a bulk route. A rule that allowed
// the bulk route already allowed the change on any one record (a bulk of
// one), so copying it to the one-record route's rule widens nothing.
var singleOfBulk = map[string]string{
	"POST /api/v1/sent-emails/bulk-delete": "DELETE /api/v1/sent-emails/:id",
}

// oneCallOfSameChange are routes added after #208 that make in one call
// what the rule's own route makes together with its first sub-records:
// a simple product with its default variant and SKU (#223), which #222
// counts as part of creating a product.
var oneCallOfSameChange = map[string]bool{
	"POST /api/v1/pms/products/simple": true,
}

// routesByRule reads a snapshot: the routes each rule allows as their own
// rule (a ByParam line counts as its route), and the routes each rule
// includes ("(also ...)").
func routesByRule(t *testing.T, snapshot string) (own, included map[string]map[string]bool) {
	t.Helper()
	own, included = map[string]map[string]bool{}, map[string]map[string]bool{}
	add := func(m map[string]map[string]bool, rule, route string) {
		if m[rule] == nil {
			m[rule] = map[string]bool{}
		}
		m[rule][route] = true
	}
	for _, line := range strings.Split(strings.TrimSpace(snapshot), "\n") {
		route, rule, ok := strings.Cut(line, " -> ")
		require.True(t, ok, line)
		if !strings.Contains(rule, ".") {
			continue // staff, read, public
		}
		route, _, _ = strings.Cut(route, " (")
		rule, also, hasAlso := strings.Cut(rule, " (also ")
		add(own, rule, route)
		if hasAlso {
			for _, incl := range strings.Split(strings.TrimSuffix(also, ")"), ", ") {
				if incl == ownRecordsOnly {
					continue
				}
				add(included, incl, route)
			}
		}
	}
	return own, included
}

// ownRecordsOnly ends a snapshot line's "(also ...)" list when the
// including rules reach only the caller's own records.
const ownRecordsOnly = "own records only"

func readFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.FromSlash(path))
	require.NoError(t, err)
	return string(raw)
}

// renamedGrants works out what the migration must copy: for each rule
// granted before #208 that no route checks any more, the new rules of
// the routes it allowed -- each only when the new rule allows nothing the
// old one didn't (a copied grant never widens). A rule that still exists
// keeps its name and now allows only its own record's change: its
// sub-records' changes are not copied to it.
func renamedGrants(t *testing.T) (copied [][2]string, skipped [][2]string) {
	before, _ := routesByRule(t, readFile(t, routeRulesBefore208))
	now, _ := routesByRule(t, routeRulesSnapshot(t))
	for oldRule, oldRoutes := range before {
		if _, kept := now[oldRule]; kept {
			continue
		}
		oldRoutes := maps.Clone(oldRoutes)
		for route := range oldRoutes {
			if single, ok := singleOfBulk[route]; ok {
				oldRoutes[single] = true
			}
		}
		for newRule, newRoutes := range now {
			covers, inside := false, true
			for route := range newRoutes {
				if oldRoutes[route] {
					covers = true
				} else {
					inside = false
				}
			}
			switch {
			case covers && inside:
				copied = append(copied, [2]string{oldRule, newRule})
			case covers:
				skipped = append(skipped, [2]string{oldRule, newRule})
			}
		}
	}
	less := func(a, b [2]string) int { return strings.Compare(a[0]+" "+a[1], b[0]+" "+b[1]) }
	slices.SortFunc(copied, less)
	slices.SortFunc(skipped, less)
	return copied, skipped
}

// TestRouteRulesNeverWiden: a rule that existed before #208 allows no
// route it didn't allow then, so no grant an owner made silently gives
// more than before -- except bulk variants of the same change, and the
// sub-steps of its action that route_access.go declares it includes
// (#222: an explicit, reviewed grant, listed in the snapshot). An
// inclusion on a route that addresses a record by its path reaches only
// the caller's own records (#231): the route is in
// routeAccess.OwnRecordOnly and ownRecordProofs proves its use case checks
// it -- the guard alone can't tell which record the action made.
func TestRouteRulesNeverWiden(t *testing.T) {
	before, _ := routesByRule(t, readFile(t, routeRulesBefore208))
	own, included := routesByRule(t, routeRulesSnapshot(t))
	declared := map[string]map[string]bool{}
	for rule, keys := range routeAccess.Includes {
		declared[string(rule)] = asSet(keys)
	}
	ownOnly := asSet(routeAccess.OwnRecordOnly)
	for rule, routes := range included {
		for route := range routes {
			assert.True(t, declared[rule][route], "%s includes %s, which route_access.go does not declare", rule, route)
			if strings.Contains(route, "/:") {
				_, proved := ownRecordProofs[route]
				assert.True(t, ownOnly[route] && proved,
					"%s includes %s, which addresses a record by its path: it would allow changing any record, not only the one the action makes. "+
						"Send that change with the action's own call instead, or list the route in routeAccess.OwnRecordOnly with a use case check and a proof in ownRecordProofs", rule, route)
			}
		}
	}
	for _, route := range routeAccess.OwnRecordOnly {
		assert.NotEmpty(t, routeAccess.IncludedBy()[route], "%s is in OwnRecordOnly but no rule includes it", route)
	}
	for _, now := range []map[string]map[string]bool{own, included} {
		for rule, routes := range now {
			old, existed := before[rule]
			if !existed {
				continue
			}
			for route := range routes {
				assert.True(t, old[route] || bulkOfSameChange[route] || oneCallOfSameChange[route] || declared[rule][route],
					"%s now allows %s, which it did not before #208 (declare it in routeAccess.Includes if it is a sub-step of the rule's action)", rule, route)
			}
		}
	}
	now := own
	// The acceptance of #208.
	assert.False(t, now["contacts.customers.delete"]["DELETE /api/v1/customers/:id/shipping-addresses/:addressId"])
	assert.False(t, now["contacts.customer_shipping_addresses.delete"]["DELETE /api/v1/customers/:id"])
}

// TestFineRulesMigrationCopiesRenamedGrants: the copy-grants migrations'
// lists of (old rule, new rule) together are exactly renamedGrants, and no
// rename that would widen a grant is copied.
func TestFineRulesMigrationCopiesRenamedGrants(t *testing.T) {
	copied, skipped := renamedGrants(t)
	assert.Empty(t, skipped, "a renamed rule's routes are split, never merged with another rule's")
	pair := regexp.MustCompile(`\('([a-z_]+\.[a-z_]+\.[a-z_]+)', '([a-z_]+\.[a-z_]+\.[a-z_]+)'\)`)
	var inMigration [][2]string
	for _, path := range renameMigrations {
		for _, m := range pair.FindAllStringSubmatch(readFile(t, path), -1) {
			inMigration = append(inMigration, [2]string{m[1], m[2]})
		}
	}
	slices.SortFunc(inMigration, func(a, b [2]string) int { return strings.Compare(a[0]+" "+a[1], b[0]+" "+b[1]) })
	var want []string
	for _, c := range copied {
		want = append(want, fmt.Sprintf("    ('%s', '%s')", c[0], c[1]))
	}
	assert.Equal(t, copied, inMigration, "the migration's renames, as they should read:\n%s", strings.Join(want, ",\n"))
}
