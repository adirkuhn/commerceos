package repositories

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"gorm.io/gorm"

	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/parties"
	suppliersDomain "github.com/adirkuhn/commerceos/domain/suppliers"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

var (
	_ customersDomain.Merger = (*CustomerRepo)(nil)
	_ suppliersDomain.Merger = (*SupplierRepo)(nil)
)

// execPartyMerge runs statements, each with the kept and the removed id
// (@keep, @drop), in order.
func execPartyMerge(tx *gorm.DB, op string, keepID, dropID string, statements []string) error {
	args := map[string]any{"keep": keepID, "drop": dropID}
	for _, s := range statements {
		if err := tx.Exec(s, args).Error; err != nil {
			return fmt.Errorf("%s: %w: %s", op, err, s)
		}
	}
	return nil
}

// moveShared moves what customers and suppliers both carry: custom field
// values (keep's own win), the bookkeeping import's links and reviews,
// and the ids sources gave the removed one.
func moveShared(kind parties.Kind) []string {
	k := "'" + string(kind) + "'"
	return []string{
		`UPDATE custom_field_values v SET entity_id = @keep WHERE entity_id = @drop
			AND NOT EXISTS (SELECT 1 FROM custom_field_values o WHERE o.entity_id = @keep AND o.definition_id = v.definition_id)`,
		`DELETE FROM custom_field_values WHERE entity_id = @drop`,
		`UPDATE moneybird_import_links SET target_id = CAST(@keep AS text) WHERE kind = ` + k + ` AND target_id = CAST(@drop AS text)`,
		`UPDATE moneybird_import_reviews SET candidate_id = @keep WHERE kind = ` + k + ` AND candidate_id = @drop`,
		`UPDATE external_refs SET entity_id = @keep WHERE entity = ` + k + ` AND entity_id = @drop`,
	}
}

// Merge folds dropID into keep (see customers.Merger). The removed one's
// unique values (web shop id, phone, client number) are cleared first, so
// keep can take them; a web shop id keep has one of already stays as a
// source id.
func (r *CustomerRepo) Merge(ctx context.Context, keep *customersDomain.Customer, dropID string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	var drop customerModel
	if err := tx.Where("id = ?", dropID).Take(&drop).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return customersDomain.ErrCustomerNotFound
		}
		return fmt.Errorf("customerRepo.Merge: %w", err)
	}
	if err := tx.Exec(`UPDATE customers SET woo_customer_id = NULL, phone_e164 = '', client_number = '' WHERE id = ?`, dropID).Error; err != nil {
		return fmt.Errorf("customerRepo.Merge: %w", err)
	}
	if err := r.Update(ctx, keep); err != nil {
		return err
	}
	if w := drop.WooCustomerID; w != nil && (keep.WooCustomerID == nil || *keep.WooCustomerID != *w) {
		rows := refRows(tenant.IDFromContext(ctx), []dedupe.Ref{{Entity: string(parties.Customer), EntityID: keep.ID,
			Source: parties.SourceWooCommerce, ExternalID: strconv.FormatInt(*w, 10)}})
		if err := tx.Create(&rows).Error; err != nil {
			return fmt.Errorf("customerRepo.Merge: web shop id: %w", err)
		}
	}
	return execPartyMerge(tx, "customerRepo.Merge", keep.ID, dropID, append([]string{
		`UPDATE sales_orders SET customer_id = @keep WHERE customer_id = @drop`,
		`UPDATE quotes SET customer_id = @keep WHERE customer_id = @drop`,
		`UPDATE invoices SET customer_id = @keep WHERE customer_id = @drop`,
		`UPDATE recurring_invoices SET customer_id = @keep WHERE customer_id = @drop`,
		`UPDATE whatsapp_messages SET customer_id = @keep WHERE customer_id = @drop`,
		`UPDATE customer_contact_persons SET customer_id = @keep WHERE customer_id = @drop`,
		// The removed one's addresses come after keep's; its default stays
		// one only when keep has none.
		`UPDATE customer_shipping_addresses a SET customer_id = @keep,
			position = a.position + (SELECT COALESCE(MAX(k.position) + 1, 0) FROM customer_shipping_addresses k WHERE k.customer_id = @keep),
			is_default = a.is_default AND NOT EXISTS (SELECT 1 FROM customer_shipping_addresses k WHERE k.customer_id = @keep AND k.is_default)
			WHERE a.customer_id = @drop`,
	}, append(moveShared(parties.Customer),
		`DELETE FROM customers WHERE id = @drop`)...))
}

// Merge folds dropID into keep (see suppliers.Merger). A product alias or
// a learnt category keep has for the same key stays keep's.
func (r *SupplierRepo) Merge(ctx context.Context, keep *suppliersDomain.Supplier, dropID string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	var n int64
	if err := tx.Model(&supplierModel{}).Where("id = ?", dropID).Count(&n).Error; err != nil {
		return fmt.Errorf("supplierRepo.Merge: %w", err)
	}
	if n == 0 {
		return suppliersDomain.ErrSupplierNotFound
	}
	if err := r.Update(ctx, keep); err != nil {
		return err
	}
	return execPartyMerge(tx, "supplierRepo.Merge", keep.ID, dropID, append([]string{
		`UPDATE purchase_orders SET supplier_id = @keep WHERE supplier_id = @drop`,
		`UPDATE incoming_documents SET supplier_id = @keep WHERE supplier_id = @drop`,
		`UPDATE supplier_cost_entries SET supplier_id = @keep WHERE supplier_id = @drop`,
		`UPDATE supplier_product_aliases a SET supplier_id = @keep WHERE supplier_id = @drop
			AND NOT EXISTS (SELECT 1 FROM supplier_product_aliases k WHERE k.supplier_id = @keep AND k.raw_key = a.raw_key)`,
		`DELETE FROM supplier_product_aliases WHERE supplier_id = @drop`,
		`UPDATE supplier_memories m SET supplier_id = @keep WHERE supplier_id = @drop
			AND NOT EXISTS (SELECT 1 FROM supplier_memories k WHERE k.supplier_id = @keep AND k.kind = m.kind AND k.description_key = m.description_key)`,
		`DELETE FROM supplier_memories WHERE supplier_id = @drop`,
	}, append(moveShared(parties.Supplier),
		`DELETE FROM suppliers WHERE id = @drop`)...))
}
