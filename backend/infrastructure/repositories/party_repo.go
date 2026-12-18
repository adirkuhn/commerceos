package repositories

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/parties"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// PartyRepo finds customers and suppliers as dedupe compares them
// (parties.Store), and keeps the ids sources gave stored records
// (dedupe.RefStore).
type PartyRepo struct{ db *gorm.DB }

func NewPartyRepo(db *gorm.DB) *PartyRepo { return &PartyRepo{db: db} }

var (
	_ parties.Store   = (*PartyRepo)(nil)
	_ dedupe.RefStore = (*PartyRepo)(nil)
)

func (r *PartyRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("partyRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

type partyRow struct {
	ID        string
	Name      string
	Email     string
	VATNumber string
	KVKNumber string
	IBAN      string
	Postcode  string
	Phone     string
	Address   string
	City      string
	Country   string
	CreatedAt time.Time
	Woo       bool
}

// The columns of a party as dedupe reads it; a customer's name is its
// company's, else the person's, and its email its own, else its billing
// address's (as the email index has it).
const (
	customerPartyColumns = `id, COALESCE(NULLIF(company_name, ''), NULLIF(btrim(COALESCE(first_name, '') || ' ' || COALESCE(last_name, '')), ''),
		COALESCE(billing_company, '')) AS name,
		COALESCE(NULLIF(email, ''), billing_email, '') AS email, COALESCE(vat_number, '') AS vat_number,
		COALESCE(kvk_number, '') AS kvk_number, COALESCE(iban, '') AS iban, COALESCE(billing_postcode, '') AS postcode,
		COALESCE(NULLIF(phone_e164, ''), billing_phone, '') AS phone, COALESCE(billing_address_1, '') AS address,
		COALESCE(billing_city, '') AS city, COALESCE(billing_country, '') AS country, date_created AS created_at,
		woo_customer_id IS NOT NULL AS woo`
	supplierPartyColumns = `id, name, email, COALESCE(vat_number, '') AS vat_number, COALESCE(kvk_number, '') AS kvk_number,
		COALESCE(iban, '') AS iban, COALESCE(postcode, '') AS postcode, phone, COALESCE(address_1, '') AS address,
		COALESCE(city, '') AS city, country, created_at, false AS woo`
)

func partyTable(kind parties.Kind) (table, columns, email string, err error) {
	switch kind {
	case parties.Customer:
		return "customers", customerPartyColumns, "party_email(COALESCE(NULLIF(email, ''), billing_email))", nil
	case parties.Supplier:
		return "suppliers", supplierPartyColumns, "party_email(email)", nil
	}
	return "", "", "", parties.ErrUnknownKind
}

// ByKeys reads the parties sharing a key, each key by its index.
func (r *PartyRepo) ByKeys(ctx context.Context, kind parties.Kind, vats, kvks, ibans, emails []string) ([]parties.Party, error) {
	table, columns, email, err := partyTable(kind)
	if err != nil {
		return nil, err
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var where []string
	var args []any
	add := func(cond string, vals []string) {
		if len(vals) > 0 {
			where = append(where, cond)
			args = append(args, vals)
		}
	}
	add("(vat_number <> '' AND party_key(vat_number) IN ?)", vats)
	add("(kvk_number <> '' AND party_key(kvk_number) IN ?)", kvks)
	add("(iban <> '' AND party_key(iban) IN ?)", ibans)
	if kind == parties.Supplier {
		add("(email <> '' AND party_email(email) IN ?)", emails)
	} else {
		add(email+" IN ?", emails)
	}
	if len(where) == 0 {
		return nil, nil
	}
	q := "SELECT " + columns + " FROM " + table + " WHERE " + where[0]
	for _, w := range where[1:] {
		q += " OR " + w
	}
	var rows []partyRow
	if err := tx.Raw(q, args...).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("partyRepo.ByKeys: %w", err)
	}
	return r.withOrigins(ctx, tx, kind, rows, true)
}

// ByName reads the suppliers whose name compares as name's: those whose
// name holds the longest word of it, through the trigram index on the
// name (idx_suppliers_name_trgm), kept when the whole name compares the
// same. Customers are not looked up by name: their name is not indexed.
func (r *PartyRepo) ByName(ctx context.Context, kind parties.Kind, name string) ([]parties.Party, error) {
	if kind != parties.Supplier {
		return nil, fmt.Errorf("partyRepo.ByName: %w", parties.ErrUnknownKind)
	}
	want := parties.NormName(name)
	word := ""
	for _, w := range strings.Fields(want) {
		if len([]rune(w)) > len([]rune(word)) {
			word = w
		}
	}
	if word == "" {
		return nil, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []partyRow
	if err := tx.Raw("SELECT "+supplierPartyColumns+" FROM suppliers WHERE immutable_unaccent(name) ILIKE immutable_unaccent(?)",
		"%"+word+"%").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("partyRepo.ByName: %w", err)
	}
	same := rows[:0]
	for _, row := range rows {
		if parties.NormName(row.Name) == want {
			same = append(same, row)
		}
	}
	return r.withOrigins(ctx, tx, kind, same, true)
}

// All reads every party of kind, with the sources that delivered it: one
// query for the parties, one for each kind of source link.
func (r *PartyRepo) All(ctx context.Context, kind parties.Kind) ([]parties.Party, error) {
	table, columns, _, err := partyTable(kind)
	if err != nil {
		return nil, err
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []partyRow
	if err := ownTenant(ctx, tx.Table(table)).Select(columns).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("partyRepo.All: %w", err)
	}
	return r.withOrigins(ctx, tx, kind, rows, false)
}

// withOrigins adds the sources of the rows; only the rows' own links are
// read when byID, all of kind's otherwise.
func (r *PartyRepo) withOrigins(ctx context.Context, tx *gorm.DB, kind parties.Kind, rows []partyRow, byID bool) ([]parties.Party, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	type origin struct {
		ID           string
		Source       string
		ConnectionID string
	}
	var origins []origin
	links := ownTenant(ctx, tx.Table("moneybird_import_links")).Select("target_id AS id, ? AS source, administration_id AS connection_id",
		parties.SourceBookkeepingImport).Where("kind = ?", string(kind))
	refs := ownTenant(ctx, tx.Table("external_refs")).Select("entity_id::text AS id, source, connection_id").Where("entity = ?", string(kind))
	if byID {
		links = links.Where("target_id IN ?", ids)
		refs = refs.Where("entity_id IN ?", ids)
	}
	for _, q := range []*gorm.DB{links, refs} {
		var got []origin
		if err := q.Scan(&got).Error; err != nil {
			return nil, fmt.Errorf("partyRepo.origins: %w", err)
		}
		origins = append(origins, got...)
	}
	by := map[string][]parties.Origin{}
	for _, o := range origins {
		by[o.ID] = append(by[o.ID], parties.Origin{Source: o.Source, ConnectionID: o.ConnectionID})
	}
	out := make([]parties.Party, len(rows))
	for i, row := range rows {
		p := parties.Party{ID: row.ID, Keys: parties.Keys{Name: row.Name, Email: row.Email, VATNumber: row.VATNumber,
			KVKNumber: row.KVKNumber, IBAN: row.IBAN, Postcode: row.Postcode},
			Phone: row.Phone, Address: row.Address, City: row.City, Country: row.Country, CreatedAt: row.CreatedAt, Origins: by[row.ID]}
		if row.Woo {
			p.Origins = append([]parties.Origin{{Source: parties.SourceWooCommerce}}, p.Origins...)
		}
		out[i] = p
	}
	return out, nil
}

// Bookings reads the entries naming the party that stand: neither
// reversed nor reversals.
func (r *PartyRepo) Bookings(ctx context.Context, kind parties.Kind, id string) ([]parties.Booking, error) {
	column := "customer_id"
	switch kind {
	case parties.Customer:
	case parties.Supplier:
		column = "supplier_id"
	default:
		return nil, parties.ErrUnknownKind
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID         string
		Kind       string
		EntryDate  time.Time
		SourceType string
		SourceID   string
	}
	err = tx.Raw(`SELECT e.id, e.kind, e.entry_date, COALESCE(e.source_type, '') AS source_type, COALESCE(e.source_id::text, '') AS source_id
		FROM journal_entries e
		WHERE e.id IN (SELECT entry_id FROM journal_lines WHERE `+column+` = ?)
		  AND e.kind <> ?
		  AND NOT EXISTS (SELECT 1 FROM journal_entries r WHERE r.reverses_entry_id = e.id)
		ORDER BY e.entry_date, e.created_at`, id, string(journal.KindReversal)).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("partyRepo.Bookings: %w", err)
	}
	out := make([]parties.Booking, len(rows))
	for i, row := range rows {
		out[i] = parties.Booking{EntryID: row.ID, Auto: row.Kind == string(journal.KindAuto), Date: row.EntryDate,
			SourceType: row.SourceType, SourceID: row.SourceID}
	}
	return out, nil
}

type externalRefModel struct {
	TenantID     string `gorm:"type:uuid"`
	Entity       string
	EntityID     string `gorm:"type:uuid"`
	Source       string
	ConnectionID string
	ExternalID   string
	CreatedAt    time.Time
}

func (externalRefModel) TableName() string { return "external_refs" }

func (r *PartyRepo) Lookup(ctx context.Context, entity, source, connectionID string, externalIDs []string) (map[string]string, error) {
	if len(externalIDs) == 0 {
		return map[string]string{}, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []externalRefModel
	if err := tx.Where("entity = ? AND source = ? AND connection_id = ? AND external_id IN ?", entity, source, connectionID, externalIDs).
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("partyRepo.Lookup: %w", err)
	}
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		out[row.ExternalID] = row.EntityID
	}
	return out, nil
}

func (r *PartyRepo) Add(ctx context.Context, refs []dedupe.Ref) error {
	if len(refs) == 0 {
		return nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	rows := refRows(tenant.IDFromContext(ctx), refs)
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&rows, 500).Error; err != nil {
		return fmt.Errorf("partyRepo.Add: %w", err)
	}
	return nil
}

func refRows(tenantID string, refs []dedupe.Ref) []externalRefModel {
	now := time.Now().UTC()
	rows := make([]externalRefModel, len(refs))
	for i, ref := range refs {
		rows[i] = externalRefModel{TenantID: tenantID, Entity: ref.Entity, EntityID: ref.EntityID, Source: ref.Source,
			ConnectionID: ref.ConnectionID, ExternalID: ref.ExternalID, CreatedAt: now}
	}
	return rows
}

func (r *PartyRepo) Of(ctx context.Context, entity, entityID string) ([]dedupe.Ref, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []externalRefModel
	if err := tx.Where("entity = ? AND entity_id = ?", entity, entityID).Order("source, connection_id, external_id").
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("partyRepo.Of: %w", err)
	}
	out := make([]dedupe.Ref, len(rows))
	for i, row := range rows {
		out[i] = dedupe.Ref{Entity: row.Entity, EntityID: row.EntityID, Source: row.Source, ConnectionID: row.ConnectionID,
			ExternalID: row.ExternalID}
	}
	return out, nil
}
