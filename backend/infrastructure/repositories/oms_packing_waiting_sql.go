package repositories

import "fmt"

// packingChangesWaitingSQL: the order has an open packing session holding
// an order change (any scan but a plain pack) -- see omsDomain.ChangesWaiting.
// Two placeholders: the in_progress status, then the pack action.
func packingChangesWaitingSQL(table string) string {
	return fmt.Sprintf(`EXISTS (SELECT 1 FROM packing_sessions ps JOIN pack_scans psc ON psc.session_id = ps.id
		WHERE ps.sales_order_id = %s.id AND ps.status = ? AND psc.action_type <> ?)`, table)
}
