package repositories

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

var (
	_ incoming.DedupeStore = (*IncomingDocumentRepo)(nil)
	_ incoming.Merger      = (*IncomingDocumentRepo)(nil)
	_ incoming.Bookings    = (*IncomingDocumentRepo)(nil)
)

// The bookkeeping import's link kinds of a purchase document: taken in,
// and taken in fully (application/mbimport).
const importPurchaseKinds = "('purchase', 'purchase_booked')"

// DedupeCandidates reads the documents holding one of the files (their
// own, or their purchase order receiving's) or of one of the suppliers,
// by index (sha, receiving hash and supplier indexes).
func (r *IncomingDocumentRepo) DedupeCandidates(ctx context.Context, files, supplierIDs []string) ([]incoming.Stored, error) {
	var where []string
	var args []any
	if len(files) > 0 {
		where = append(where, `id IN (SELECT document_id FROM incoming_document_attachments WHERE sha256 IN ?)`,
			`receiving_record_id IN (SELECT id FROM receiving_records WHERE content_hash IN ?)`)
		args = append(args, files, files)
	}
	if ids := uuids(supplierIDs); len(ids) > 0 {
		where = append(where, `supplier_id IN ?`)
		args = append(args, ids)
	}
	if len(where) == 0 {
		return nil, nil
	}
	return r.stored(ctx, strings.Join(where, " OR "), args)
}

// AllStored reads every document of the shop, in a fixed number of
// queries whatever their number.
func (r *IncomingDocumentRepo) AllStored(ctx context.Context) ([]incoming.Stored, error) {
	return r.stored(ctx, "", nil)
}

func uuids(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if _, err := uuid.Parse(s); err == nil {
			out = append(out, s)
		}
	}
	return out
}

type storedRow struct {
	ID                string
	Kind              string
	Status            string
	SupplierID        *string
	SupplierName      string
	Reference         string
	DocumentDate      *time.Time
	Currency          string
	PricesIncludeTax  bool
	ReceivingRecordID *string
	EmailID           *string
	CreatedAt         time.Time
}

// stored reads the documents matching where (all when ""), each with its
// lines, files, payments count and sources.
func (r *IncomingDocumentRepo) stored(ctx context.Context, where string, args []any) ([]incoming.Stored, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	docs := `SELECT id FROM incoming_documents`
	if where != "" {
		docs += ` WHERE ` + where
	}
	in := func(col string) string { return col + ` IN (` + docs + `)` }
	// scan runs q, which reads the documents' ids (docs) times times.
	scan := func(op string, out any, q string, times int) error {
		var all []any
		for range times {
			all = append(all, args...)
		}
		if err := tx.Raw(q, all...).Scan(out).Error; err != nil {
			return fmt.Errorf("incomingDocumentRepo.stored %s: %w", op, err)
		}
		return nil
	}

	var rows []storedRow
	if err := scan("documents", &rows, `SELECT d.id, d.kind, d.status, d.supplier_id, COALESCE(s.name, '') AS supplier_name, d.reference,
			d.document_date, d.currency, d.prices_include_tax, d.receiving_record_id, d.email_id, d.created_at
		FROM incoming_documents d LEFT JOIN suppliers s ON s.id = d.supplier_id
		WHERE `+in("d.id")+` ORDER BY d.created_at, d.id`, 1); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return []incoming.Stored{}, nil
	}
	var lines []incomingLineModel
	if err := scan("lines", &lines, `SELECT l.document_id, l.position, l.quantity_milli, l.unit_price_minor, l.unit_price_fraction_e4, l.vat_rate_basis_points, `+selfAssessedSQL()+`
		FROM incoming_document_lines l LEFT JOIN vat_codes vc ON vc.id = l.vat_code_id
		WHERE `+in("l.document_id")+` ORDER BY l.document_id, l.position`, 1); err != nil {
		return nil, err
	}
	var files []struct {
		DocumentID, SHA256, FileName, ContentType string
		FromReceiving                             bool
	}
	if err := scan("files", &files, `SELECT document_id, sha256, file_name, content_type, false AS from_receiving
			FROM incoming_document_attachments WHERE `+in("document_id")+`
		UNION ALL
		SELECT d.id, r.content_hash, r.invoice_file_name, COALESCE(r.content_type, ''), true
			FROM incoming_documents d JOIN receiving_records r ON r.id = d.receiving_record_id
			WHERE r.content_hash <> '' AND `+in("d.id"), 2); err != nil {
		return nil, err
	}
	var pays []struct {
		DocumentID string
		N          int
		Paid       int64
	}
	if err := scan("payments", &pays, `SELECT document_id, count(*) AS n, COALESCE(sum(amount_minor), 0) AS paid
		FROM incoming_document_payments WHERE `+in("document_id")+` GROUP BY document_id`, 1); err != nil {
		return nil, err
	}
	var refs []struct{ EntityID, Source, ConnectionID, ExternalID string }
	if err := scan("refs", &refs, `SELECT entity_id, source, connection_id, external_id FROM external_refs
		WHERE entity = '`+incoming.RefEntity+`' AND `+in("entity_id"), 1); err != nil {
		return nil, err
	}
	var links []struct{ TargetID, AdministrationID, SourceID string }
	if err := scan("import links", &links, `SELECT target_id, administration_id, source_id FROM moneybird_import_links
		WHERE kind = 'purchase' AND target_id IN (SELECT id::text FROM incoming_documents`+whereOf(where)+`)`, 1); err != nil {
		return nil, err
	}

	out := make([]incoming.Stored, len(rows))
	at := make(map[string]int, len(rows))
	for i, m := range rows {
		out[i] = incoming.Stored{Document: incoming.Document{ID: m.ID, Kind: incoming.Kind(m.Kind), Status: incoming.Status(m.Status),
			SupplierID: m.SupplierID, SupplierName: m.SupplierName, Reference: m.Reference, DocumentDate: utcDate(m.DocumentDate),
			Currency: m.Currency, PricesIncludeTax: m.PricesIncludeTax, ReceivingRecordID: m.ReceivingRecordID, CreatedAt: m.CreatedAt}}
		at[m.ID] = i
		if m.EmailID != nil {
			out[i].Sources = append(out[i].Sources, incoming.SourceRef{Source: incoming.SourceEmail})
		}
		if m.ReceivingRecordID != nil {
			out[i].Sources = append(out[i].Sources, incoming.SourceRef{Source: incoming.SourcePurchaseOrder, ExternalID: *m.ReceivingRecordID})
		}
	}
	for _, l := range lines {
		if i, ok := at[l.DocumentID]; ok {
			out[i].Lines = append(out[i].Lines, incoming.Line{Position: l.Position, QuantityMilli: l.QuantityMilli,
				UnitPriceMinor: l.UnitPriceMinor, UnitPriceFractionE4: l.UnitPriceFractionE4, VATRateBasisPoints: l.VATRateBasisPoints, SelfAssessed: l.SelfAssessed})
		}
	}
	for _, f := range files {
		if i, ok := at[f.DocumentID]; ok {
			out[i].Attachments = append(out[i].Attachments, incoming.Attachment{DocumentID: f.DocumentID, SHA256: f.SHA256,
				FileName: f.FileName, ContentType: f.ContentType, FromReceiving: f.FromReceiving})
		}
	}
	for _, p := range pays {
		if i, ok := at[p.DocumentID]; ok {
			out[i].Payments, out[i].PaidMinor = p.N, p.Paid
		}
	}
	for _, ref := range refs {
		if i, ok := at[ref.EntityID]; ok {
			out[i].Sources = append(out[i].Sources, incoming.SourceRef{Source: ref.Source, ConnectionID: ref.ConnectionID, ExternalID: ref.ExternalID})
		}
	}
	for _, l := range links {
		if i, ok := at[l.TargetID]; ok {
			out[i].Sources = append(out[i].Sources, incoming.SourceRef{Source: incoming.SourceBookkeepingImport,
				ConnectionID: l.AdministrationID, ExternalID: l.SourceID})
		}
	}
	for i := range out {
		if len(out[i].Sources) == 0 {
			out[i].Sources = []incoming.SourceRef{{Source: incoming.SourceUpload}}
		}
	}
	return out, nil
}

func whereOf(where string) string {
	if where == "" {
		return ""
	}
	return " WHERE " + where
}

// Merge folds dropID into keepID (see incoming.Merger).
func (r *IncomingDocumentRepo) Merge(ctx context.Context, keepID, dropID string) (incoming.Merged, error) {
	var out incoming.Merged
	tx, err := r.tx(ctx)
	if err != nil {
		return out, err
	}
	var both []incomingDocumentModel
	if err := tx.Where("id IN ?", []string{keepID, dropID}).Find(&both).Error; err != nil {
		return out, fmt.Errorf("incomingDocumentRepo.Merge: %w", err)
	}
	var keep, drop *incomingDocumentModel
	for i := range both {
		switch both[i].ID {
		case keepID:
			keep = &both[i]
		case dropID:
			drop = &both[i]
		}
	}
	if keep == nil || drop == nil || keepID == dropID {
		return out, incoming.ErrNotFound
	}
	args := map[string]any{"keep": keepID, "drop": dropID}
	count := func(q string) (int64, error) {
		var n int64
		err := tx.Raw(q, args).Scan(&n).Error
		return n, err
	}
	if n, err := count(`SELECT count(*) FROM fixed_assets WHERE incoming_document_id = @drop AND deleted_at IS NULL`); err != nil {
		return out, fmt.Errorf("incomingDocumentRepo.Merge assets: %w", err)
	} else if n > 0 {
		return out, incoming.ErrMergeAssets
	}
	if n, err := count(`SELECT count(*) FROM payment_batch_items a JOIN payment_batch_items b ON b.batch_id = a.batch_id
		WHERE a.document_id = @drop AND b.document_id = @keep`); err != nil {
		return out, fmt.Errorf("incomingDocumentRepo.Merge batches: %w", err)
	} else if n > 0 {
		return out, incoming.ErrMergeSameBatch
	}

	// drop's files keep has already (its own or its receiving's) go: the
	// kept one shows that file once.
	var dups []incomingAttachmentModel
	if err := tx.Raw(`SELECT a.* FROM incoming_document_attachments a WHERE a.document_id = @drop AND (
			EXISTS (SELECT 1 FROM incoming_document_attachments k WHERE k.document_id = @keep AND k.sha256 = a.sha256)
			OR EXISTS (SELECT 1 FROM incoming_documents k JOIN receiving_records rr ON rr.id = k.receiving_record_id
				WHERE k.id = @keep AND rr.content_hash = a.sha256))`, args).Scan(&dups).Error; err != nil {
		return out, fmt.Errorf("incomingDocumentRepo.Merge files: %w", err)
	}
	for _, a := range dups {
		out.Removed = append(out.Removed, incoming.Attachment{ID: a.ID, DocumentID: a.DocumentID, FileName: a.FileName,
			ContentType: a.ContentType, SizeBytes: a.SizeBytes, SHA256: a.SHA256, URL: a.URL, CreatedAt: a.CreatedAt})
	}
	if len(dups) > 0 {
		ids := make([]string, len(dups))
		for i, a := range dups {
			ids[i] = a.ID
		}
		if err := tx.Where("id IN ?", ids).Delete(&incomingAttachmentModel{}).Error; err != nil {
			return out, fmt.Errorf("incomingDocumentRepo.Merge files: %w", err)
		}
	}
	moved := tx.Exec(`UPDATE incoming_document_attachments SET document_id = @keep WHERE document_id = @drop`, args)
	if moved.Error != nil {
		return out, fmt.Errorf("incomingDocumentRepo.Merge files: %w", moved.Error)
	}
	out.Files = int(moved.RowsAffected)

	// The purchase order receiving moves when keep has none (both having
	// one is refused before, incoming.CheckMerge); it is unique, so drop
	// lets go of it first.
	if drop.ReceivingRecordID != nil && keep.ReceivingRecordID == nil {
		if err := tx.Exec(`UPDATE incoming_documents SET receiving_record_id = NULL, booking_id = NULL WHERE id = @drop`, args).Error; err != nil {
			return out, fmt.Errorf("incomingDocumentRepo.Merge receiving: %w", err)
		}
		if err := tx.Exec(`UPDATE incoming_documents SET receiving_record_id = ?, booking_id = ? WHERE id = ?`,
			*drop.ReceivingRecordID, drop.BookingID, keepID).Error; err != nil {
			return out, incomingConstraintError("Merge receiving", err)
		}
	}
	if drop.EmailID != nil {
		if keep.EmailID == nil {
			if err := tx.Exec(`UPDATE incoming_documents SET email_id = ? WHERE id = ?`, *drop.EmailID, keepID).Error; err != nil {
				return out, fmt.Errorf("incomingDocumentRepo.Merge mail: %w", err)
			}
		} else if err := r.keepMailRef(ctx, tx, keepID, *drop.EmailID); err != nil {
			return out, err
		}
	}
	return out, execPartyMerge(tx, "incomingDocumentRepo.Merge", keepID, dropID, []string{
		`UPDATE incoming_document_payments SET document_id = @keep WHERE document_id = @drop`,
		`UPDATE payment_batch_items SET document_id = @keep WHERE document_id = @drop`,
		`UPDATE bank_match_proposals p SET incoming_document_id = @keep WHERE incoming_document_id = @drop
			AND NOT EXISTS (SELECT 1 FROM bank_match_proposals k WHERE k.incoming_document_id = @keep AND k.transaction_id = p.transaction_id)`,
		`DELETE FROM bank_match_proposals WHERE incoming_document_id = @drop`,
		`UPDATE moneybird_import_links SET target_id = CAST(@keep AS text) WHERE kind IN ` + importPurchaseKinds + ` AND target_id = CAST(@drop AS text)`,
		`UPDATE external_refs SET entity_id = @keep WHERE entity = '` + incoming.RefEntity + `' AND entity_id = @drop`,
		// A booked document's custom fields are fixed (the database
		// refuses a change): only a draft kept takes the values it lacks.
		// The rest go with the removed document (its delete clears them).
		`UPDATE custom_field_values v SET entity_id = @keep WHERE entity_id = @drop
			AND EXISTS (SELECT 1 FROM incoming_documents k WHERE k.id = @keep AND k.status = 'draft')
			AND NOT EXISTS (SELECT 1 FROM custom_field_values o WHERE o.entity_id = @keep AND o.definition_id = v.definition_id)`,
		`UPDATE supplier_memories SET document_id = @keep WHERE document_id = @drop`,
		`UPDATE incoming_recognitions SET memory_document_id = @keep WHERE memory_document_id = @drop`,
		`DELETE FROM incoming_documents WHERE id = @drop`,
	})
}

// keepMailRef keeps the mail of the document merged away as a source id
// of the one kept, which has a mail of its own.
func (r *IncomingDocumentRepo) keepMailRef(ctx context.Context, tx *gorm.DB, keepID, emailID string) error {
	var key string
	if err := tx.Raw(`SELECT message_key FROM incoming_emails WHERE id = ?`, emailID).Scan(&key).Error; err != nil {
		return fmt.Errorf("incomingDocumentRepo.Merge mail: %w", err)
	}
	if key == "" {
		return nil
	}
	rows := refRows(tenant.IDFromContext(ctx), []dedupe.Ref{{Entity: incoming.RefEntity, EntityID: keepID, Source: incoming.SourceEmail, ExternalID: key}})
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&rows).Error; err != nil {
		return fmt.Errorf("incomingDocumentRepo.Merge mail: %w", err)
	}
	return nil
}

// BookedOn reads the dates of the entries, not reversed, the sources
// (type:id) posted.
func (r *IncomingDocumentRepo) BookedOn(ctx context.Context, sources []string) ([]time.Time, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	return bookedOn(tx, "incomingDocumentRepo.BookedOn", sources)
}

// bookedOn reads the dates of the entries, not reversed, the sources
// (type:id, as posting names them) posted.
func bookedOn(tx *gorm.DB, op string, sources []string) ([]time.Time, error) {
	byType := map[string][]string{}
	for _, s := range sources {
		t, id, ok := strings.Cut(s, ":")
		if _, err := uuid.Parse(id); ok && err == nil && t != "" {
			byType[t] = append(byType[t], id)
		}
	}
	if len(byType) == 0 {
		return nil, nil
	}
	types := make([]string, 0, len(byType))
	for t := range byType {
		types = append(types, t)
	}
	sort.Strings(types)
	var conds []string
	args := []any{}
	for _, t := range types {
		conds = append(conds, "(e.source_type = ? AND e.source_id IN ?)")
		args = append(args, t, byType[t])
	}
	args = append(args, string(journal.KindReversal))
	var dates []time.Time
	if err := tx.Raw(`SELECT e.entry_date FROM journal_entries e WHERE (`+strings.Join(conds, " OR ")+`) AND e.kind <> ?
		AND NOT EXISTS (SELECT 1 FROM journal_entries r WHERE r.reverses_entry_id = e.id)`, args...).Scan(&dates).Error; err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	for i := range dates {
		dates[i] = dates[i].UTC()
	}
	return dates, nil
}

var _ incoming.ReceivingLinker = (*IncomingDocumentRepo)(nil)

// AdoptReceiving links the draft id to a purchase order's receiving (see
// incoming.ReceivingLinker).
func (r *IncomingDocumentRepo) AdoptReceiving(ctx context.Context, id, receivingID string, supplierID, deliveryID *string, sha string) ([]incoming.Attachment, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	res := tx.Exec(`UPDATE incoming_documents SET receiving_record_id = ?, supplier_id = COALESCE(supplier_id, ?),
			booking_id = COALESCE(booking_id, ?), updated_at = NOW()
		WHERE id = ? AND status = 'draft' AND receiving_record_id IS NULL`, receivingID, supplierID, deliveryID, id)
	if res.Error != nil {
		return nil, incomingConstraintError("AdoptReceiving", res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, incoming.ErrNotDraft
	}
	var own []incomingAttachmentModel
	if err := tx.Where("document_id = ? AND sha256 = ?", id, sha).Find(&own).Error; err != nil {
		return nil, fmt.Errorf("incomingDocumentRepo.AdoptReceiving: %w", err)
	}
	out := make([]incoming.Attachment, len(own))
	for i, a := range own {
		out[i] = incoming.Attachment{ID: a.ID, DocumentID: a.DocumentID, FileName: a.FileName, ContentType: a.ContentType,
			SizeBytes: a.SizeBytes, SHA256: a.SHA256, URL: a.URL, CreatedAt: a.CreatedAt}
	}
	if len(own) > 0 {
		if err := tx.Where("document_id = ? AND sha256 = ?", id, sha).Delete(&incomingAttachmentModel{}).Error; err != nil {
			return nil, fmt.Errorf("incomingDocumentRepo.AdoptReceiving: %w", err)
		}
	}
	return out, nil
}
