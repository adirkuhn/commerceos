package repositories

import "fmt"

// packingChangesWaitingSQL: the order has an open packing session holding
// an order change (any scan but a plain pack) -- see omsDomain.ChangesWaiting.
// Two placeholders: the in_progress status, then the pack action.
//
// Uncorrelated on purpose: the set of such orders (a handful of open
// packings) is worked out once. Correlated per order, the planner priced
// it per row of the whole order history (~615,000 on 13k orders), over
// jit_above_cost, and the queue counts spent ~0.5 s each compiling it.
func packingChangesWaitingSQL(table string) string {
	return fmt.Sprintf(`%s.id IN (SELECT ps.sales_order_id FROM packing_sessions ps
		WHERE ps.status = ? AND EXISTS (SELECT 1 FROM pack_scans psc WHERE psc.session_id = ps.id AND psc.action_type <> ?))`, table)
}
