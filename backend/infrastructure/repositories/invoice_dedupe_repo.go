package repositories

import (
	"context"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

var (
	_ invoices.DedupeStore = (*InvoiceRepo)(nil)
	_ invoices.Merger      = (*InvoiceRepo)(nil)
	_ invoices.Bookings    = (*InvoiceRepo)(nil)
)

// The bookkeeping import's link kinds of a sales invoice: one sent from
// it, one it recorded from elsewhere, and the mark that its PDF came in
// (application/mbimport).
const importSaleKinds = "('sales_invoice', 'external_sales_invoice', 'original')"

// DedupeCandidates reads the invoices whose number, as it compares
// (party_key, invoices.NumberKey), is one of keys: by index
// (invoices_number_key_idx).
func (r *InvoiceRepo) DedupeCandidates(ctx context.Context, keys []string) ([]invoices.Stored, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	// The tenant named as well: the index leads with it.
	return r.stored(ctx, `tenant_id = ? AND number <> '' AND party_key(number) IN ?`, []any{tenant.IDFromContext(ctx), keys})
}

// AllStored reads every invoice of the shop, in a fixed number of queries
// whatever their number.
func (r *InvoiceRepo) AllStored(ctx context.Context) ([]invoices.Stored, error) {
	return r.stored(ctx, "", nil)
}

type storedInvoiceRow struct {
	ID               string
	Number           string
	Status           string
	External         bool
	CustomerID       *string
	SalesOrderID     *string
	RecurringID      *string `gorm:"column:recurring_invoice_id"`
	CreditsInvoiceID *string
	BillToName       string
	Reference        string
	Currency         string
	PricesIncludeTax bool
	IssueDate        *time.Time
	FileName         *string
	OrderNumber      *string
	ExternalOrderID  *string
	CreatedAt        time.Time
}

// stored reads the invoices matching where (all when ""), each with its
// lines, payments and sends counted, its order's keys and its sources.
func (r *InvoiceRepo) stored(ctx context.Context, where string, args []any) ([]invoices.Stored, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	ids := `SELECT id FROM invoices`
	if where != "" {
		ids += ` WHERE ` + where
	}
	in := func(col string) string { return col + ` IN (` + ids + `)` }
	scan := func(op string, out any, q string) error {
		if err := tx.Raw(q, args...).Scan(out).Error; err != nil {
			return fmt.Errorf("invoiceRepo.stored %s: %w", op, err)
		}
		return nil
	}

	var rows []storedInvoiceRow
	if err := scan("invoices", &rows, `SELECT i.id, i.number, i.status, i.external, i.customer_id, i.sales_order_id, i.recurring_invoice_id,
			i.credits_invoice_id, i.bill_to_name, i.reference, i.currency, i.prices_include_tax, i.issue_date, i.file_name,
			o.number AS order_number, o.external_order_id, i.created_at
		FROM invoices i LEFT JOIN sales_orders o ON o.id = i.sales_order_id
		WHERE `+in("i.id")+` ORDER BY i.created_at, i.id`); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return []invoices.Stored{}, nil
	}
	var lines []struct {
		InvoiceID          string
		QuantityMilli      int64
		UnitPriceMinor     int64
		VATRateBasisPoints int `gorm:"column:vat_rate_basis_points"`
		NetMinor           *int64
		VATMinor           *int64 `gorm:"column:vat_minor"`
	}
	if err := scan("lines", &lines, `SELECT invoice_id, quantity_milli, unit_price_minor, vat_rate_basis_points, net_minor, vat_minor
		FROM invoice_lines WHERE `+in("invoice_id")+` ORDER BY invoice_id, position`); err != nil {
		return nil, err
	}
	var pays []struct {
		InvoiceID string
		N         int
		Paid      int64
	}
	if err := scan("payments", &pays, `SELECT invoice_id, count(*) AS n, COALESCE(sum(amount_minor), 0) AS paid
		FROM invoice_payments WHERE `+in("invoice_id")+` GROUP BY invoice_id`); err != nil {
		return nil, err
	}
	var sends []struct {
		InvoiceID string
		N         int
	}
	if err := scan("sends", &sends, `SELECT invoice_id, count(*) AS n FROM invoice_sends
		WHERE sent_at IS NOT NULL AND `+in("invoice_id")+` GROUP BY invoice_id`); err != nil {
		return nil, err
	}
	var refs []struct{ EntityID, Source, ConnectionID, ExternalID string }
	if err := scan("refs", &refs, `SELECT entity_id, source, connection_id, external_id FROM external_refs
		WHERE entity = '`+invoices.RefEntity+`' AND `+in("entity_id")); err != nil {
		return nil, err
	}
	var links []struct{ TargetID, AdministrationID, SourceID string }
	if err := scan("import links", &links, `SELECT target_id, administration_id, source_id FROM `+ImportLinksTable+`
		WHERE kind IN ('sales_invoice', 'external_sales_invoice') AND target_id IN (SELECT id::text FROM invoices`+whereOf(where)+`)`); err != nil {
		return nil, err
	}

	out := make([]invoices.Stored, len(rows))
	at := make(map[string]int, len(rows))
	for i, m := range rows {
		s := invoices.Stored{Invoice: invoices.Invoice{ID: m.ID, Number: m.Number, Status: invoices.Status(m.Status), External: m.External,
			CustomerID: m.CustomerID, SalesOrderID: m.SalesOrderID, RecurringID: m.RecurringID, CreditsInvoiceID: m.CreditsInvoiceID,
			BillTo: invoices.BillTo{Name: m.BillToName}, Reference: m.Reference, Currency: m.Currency, PricesIncludeTax: m.PricesIncludeTax,
			IssueDate: utcDate(m.IssueDate), CreatedAt: m.CreatedAt}}
		if m.FileName != nil {
			s.File = &invoices.ExternalFile{Name: *m.FileName}
		}
		for _, k := range []*string{m.OrderNumber, m.ExternalOrderID} {
			if k != nil && *k != "" {
				s.OrderKeys = append(s.OrderKeys, *k)
			}
		}
		out[i], at[m.ID] = s, i
	}
	for _, l := range lines {
		if i, ok := at[l.InvoiceID]; ok {
			out[i].Lines = append(out[i].Lines, invoices.Line{QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor,
				VATRateBasisPoints: l.VATRateBasisPoints, NetMinor: l.NetMinor, VATMinor: l.VATMinor})
		}
	}
	for _, p := range pays {
		if i, ok := at[p.InvoiceID]; ok {
			out[i].Payments, out[i].PaidMinor = p.N, p.Paid
		}
	}
	for _, s := range sends {
		if i, ok := at[s.InvoiceID]; ok {
			out[i].Sends = s.N
		}
	}
	for _, l := range links {
		if i, ok := at[l.TargetID]; ok {
			out[i].Sources = append(out[i].Sources, invoices.SourceRef{Source: invoices.SourceBookkeepingImport,
				ConnectionID: l.AdministrationID, ExternalID: l.SourceID})
		}
	}
	for _, ref := range refs {
		if i, ok := at[ref.EntityID]; ok {
			out[i].Sources = append(out[i].Sources, invoices.SourceRef{Source: ref.Source, ConnectionID: ref.ConnectionID, ExternalID: ref.ExternalID})
		}
	}
	for i := range out {
		s := &out[i]
		if s.SalesOrderID != nil {
			s.Sources = append(s.Sources, invoices.SourceRef{Source: invoices.SourceOrder, ExternalID: *s.SalesOrderID})
		}
		if s.RecurringID != nil {
			s.Sources = append(s.Sources, invoices.SourceRef{Source: invoices.SourceRecurring, ExternalID: *s.RecurringID})
		}
		if len(s.Sources) == 0 {
			src := invoices.SourceManual
			if s.External {
				src = invoices.SourceExternal
			}
			s.Sources = []invoices.SourceRef{{Source: src}}
		}
	}
	return out, nil
}

// Merge folds dropID into keepID (see invoices.Merger).
func (r *InvoiceRepo) Merge(ctx context.Context, keepID, dropID string) (invoices.Merged, error) {
	var out invoices.Merged
	tx, err := r.tx(ctx)
	if err != nil {
		return out, err
	}
	var both []invoiceModel
	if err := tx.Where("id IN ?", []string{keepID, dropID}).Find(&both).Error; err != nil {
		return out, fmt.Errorf("invoiceRepo.Merge: %w", err)
	}
	var keep, drop *invoiceModel
	for i := range both {
		switch both[i].ID {
		case keepID:
			keep = &both[i]
		case dropID:
			drop = &both[i]
		}
	}
	if keep == nil || drop == nil || keepID == dropID {
		return out, invoices.ErrNotFound
	}
	args := map[string]any{"keep": keepID, "drop": dropID}
	moved := tx.Exec(`UPDATE invoice_payments SET invoice_id = @keep WHERE invoice_id = @drop`, args)
	if moved.Error != nil {
		return out, fmt.Errorf("invoiceRepo.Merge payments: %w", moved.Error)
	}
	out.Payments = int(moved.RowsAffected)
	// The order refunds recorded on drop are recorded on keep now (#295).
	if err := tx.Exec(`UPDATE sales_order_refunds SET invoice_id = @keep WHERE invoice_id = @drop`, args).Error; err != nil {
		return out, fmt.Errorf("invoiceRepo.Merge refunds: %w", err)
	}
	// A draft credit note's refunds go with it into a credit note of the
	// same invoice (application/invoices lets go of them first otherwise).
	if err := tx.Exec(`UPDATE sales_order_refunds SET credit_note_id = @keep WHERE credit_note_id = @drop
		AND EXISTS (SELECT 1 FROM invoices k WHERE k.id = @keep AND k.credits_invoice_id = sales_order_refunds.invoice_id)`, args).Error; err != nil {
		return out, fmt.Errorf("invoiceRepo.Merge credited refunds: %w", err)
	}

	// The order and the recurring invoice it came from move when keep has
	// none; an order has one invoice, so drop lets go of it first. One
	// recorded from elsewhere may name an order, not a recurring invoice.
	if drop.SalesOrderID != nil && keep.SalesOrderID == nil {
		if err := tx.Exec(`UPDATE invoices SET sales_order_id = NULL WHERE id = @drop`, args).Error; err != nil {
			return out, fmt.Errorf("invoiceRepo.Merge order: %w", err)
		}
		if err := tx.Exec(`UPDATE invoices SET sales_order_id = ? WHERE id = ?`, *drop.SalesOrderID, keepID).Error; err != nil {
			return out, invoiceConstraintError("Merge order", err)
		}
	}
	if drop.RecurringID != nil && keep.RecurringID == nil && !keep.External {
		if err := tx.Exec(`UPDATE invoices SET recurring_invoice_id = ? WHERE id = ?`, *drop.RecurringID, keepID).Error; err != nil {
			return out, fmt.Errorf("invoiceRepo.Merge recurring: %w", err)
		}
	}
	// drop's original goes onto an external keep that has none; else its
	// stored file is the caller's to delete.
	if drop.FileURL != nil {
		file := &invoices.ExternalFile{URL: *drop.FileURL, Name: deref(drop.FileName)}
		if keep.External && keep.FileURL == nil {
			if err := tx.Exec(`UPDATE invoices SET file_url = NULL, file_name = NULL WHERE id = @drop`, args).Error; err != nil {
				return out, fmt.Errorf("invoiceRepo.Merge original: %w", err)
			}
			if err := tx.Exec(`UPDATE invoices SET file_url = ?, file_name = ? WHERE id = ?`, file.URL, file.Name, keepID).Error; err != nil {
				return out, fmt.Errorf("invoiceRepo.Merge original: %w", err)
			}
		} else {
			out.RemovedFile = file
		}
	}
	return out, execPartyMerge(tx, "invoiceRepo.Merge", keepID, dropID, []string{
		`UPDATE bank_match_proposals p SET invoice_id = @keep WHERE invoice_id = @drop
			AND NOT EXISTS (SELECT 1 FROM bank_match_proposals k WHERE k.invoice_id = @keep AND k.transaction_id = p.transaction_id)`,
		`DELETE FROM bank_match_proposals WHERE invoice_id = @drop`,
		`UPDATE ` + ImportLinksTable + ` SET target_id = CAST(@keep AS text) WHERE kind IN ` + importSaleKinds + ` AND target_id = CAST(@drop AS text)`,
		`UPDATE external_refs SET entity_id = @keep WHERE entity = '` + invoices.RefEntity + `' AND entity_id = @drop`,
		// An issued invoice's custom fields are fixed (the database
		// refuses a change): only a draft kept takes the values it lacks.
		// The rest go with the removed invoice (its delete clears them).
		`UPDATE custom_field_values v SET entity_id = @keep WHERE entity_id = @drop
			AND EXISTS (SELECT 1 FROM invoices k WHERE k.id = @keep AND k.status = 'draft')
			AND NOT EXISTS (SELECT 1 FROM custom_field_values o WHERE o.entity_id = @keep AND o.definition_id = v.definition_id)`,
		// A draft or an invoice recorded from elsewhere has no sends or
		// reminders (only one issued here is sent); its lines go with it.
		`DELETE FROM invoices WHERE id = @drop`,
	})
}

// BookedOn reads the dates of the entries, not reversed, the sources
// (type:id) posted.
func (r *InvoiceRepo) BookedOn(ctx context.Context, sources []string) ([]time.Time, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	return bookedOn(tx, "invoiceRepo.BookedOn", sources)
}
