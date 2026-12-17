package parties

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// Kind is customer or supplier.
type Kind string

const (
	Customer Kind = "customer"
	Supplier Kind = "supplier"
)

func (k Kind) Valid() bool { return k == Customer || k == Supplier }

// Sources a party can come from. A party stored by hand, or from a
// document read on arrival, names none.
const (
	SourceWooCommerce = "woocommerce"
	// SourceBookkeepingImport is the import of another bookkeeping app's
	// administration (its links are kept by the import itself).
	SourceBookkeepingImport = "bookkeeping_import"
)

// Keys are what tells parties apart, as written. Name is the company
// name, else the person's name.
type Keys struct {
	Name      string
	Email     string
	VATNumber string
	KVKNumber string
	IBAN      string
	Postcode  string
}

// normal is Keys as they compare.
type normal struct{ name, email, vat, kvk, iban, postcode string }

func (k Keys) normal() normal {
	return normal{name: NormName(k.Name), email: NormEmail(k.Email), vat: NormVAT(k.VATNumber), kvk: NormKVK(k.KVKNumber),
		iban: NormIBAN(k.IBAN), postcode: NormPostcode(k.Postcode)}
}

// Origin is a source that delivered a stored party.
type Origin struct {
	Source       string
	ConnectionID string
}

// Party is a stored customer or supplier as dedupe compares and shows it.
type Party struct {
	ID string
	Keys
	Phone     string
	Address   string
	City      string
	Country   string
	CreatedAt time.Time
	// Origins are the sources that delivered it.
	Origins []Origin
}

func (p Party) from(source, connectionID string) bool {
	for _, o := range p.Origins {
		if o.Source == source && o.ConnectionID == connectionID {
			return true
		}
	}
	return false
}

// Candidate is a party a source is about to store. Source, ConnectionID
// and ExternalID name it at its source, when it has an id there.
type Candidate struct {
	Keys
	Source       string
	ConnectionID string
	ExternalID   string
}

// Reason is what two parties share.
type Reason string

const (
	ByVAT   Reason = "vat"
	ByKVK   Reason = "kvk"
	ByIBAN  Reason = "iban"
	ByEmail Reason = "email"
	// ByNamePostcode is the same name at the same postcode: proposed
	// only, never linked without the shop.
	ByNamePostcode Reason = "name_postcode"
	// ByName is the same name where nothing else can be compared: no
	// VAT, KVK or IBAN number, email or postcode that both have (one is
	// typed with a name only, as a supplier made on a purchase order).
	// Proposed only, never linked without the shop.
	ByName Reason = "name"
)

// strong is whether a shared r is enough to link a party of kind without
// asking. An email names a customer; a supplier's (an accounts
// department, a mailbox several companies share) only proposes.
func (r Reason) strong(kind Kind) bool {
	switch r {
	case ByVAT, ByKVK, ByIBAN:
		return true
	case ByEmail:
		return kind == Customer
	}
	return false
}

// conflict is true when two parties each have a VAT or a KVK number and
// they differ: two companies, whatever else they share.
func conflict(a, b normal) bool {
	return a.vat != "" && b.vat != "" && a.vat != b.vat || a.kvk != "" && b.kvk != "" && a.kvk != b.kvk
}

// comparable is true when a and b both have one of the VAT, KVK or IBAN
// numbers, the email or the postcode: something besides the name that
// tells them apart, or pairs them by itself.
func comparable(a, b normal) bool {
	for _, f := range [][2]string{{a.vat, b.vat}, {a.kvk, b.kvk}, {a.iban, b.iban}, {a.email, b.email}, {a.postcode, b.postcode}} {
		if f[0] != "" && f[1] != "" {
			return true
		}
	}
	return false
}

// Booking is a journal entry naming a party, not reversed: what merging
// the party away must post again.
type Booking struct {
	EntryID string
	// Auto is an entry posted from a document (SourceType, SourceID);
	// any other was typed in and cannot be posted again.
	Auto       bool
	Date       time.Time
	SourceType string
	SourceID   string
}

var (
	ErrUnknownKind = errs.New("PARTY_UNKNOWN_KIND", "kind is customer or supplier")
	ErrMergeSame   = errs.New("PARTY_MERGE_SAME", "a customer or supplier cannot be merged with itself")
	ErrMergeLocked = errs.New("PARTY_MERGE_LOCKED", "the one to remove has bookings in a closed year, a filed VAT period or before the books start; keep that one and merge the other into it")
	ErrMergeManual = errs.New("PARTY_MERGE_MANUAL_BOOKINGS", "the one to remove is named on journal entries typed in by hand; keep that one and merge the other into it")
)

// Store finds stored parties. Every call runs in the caller's tenant
// transaction.
type Store interface {
	// ByKeys are the parties of kind with one of the VAT, KVK or IBAN
	// numbers or emails (all as they compare); looked up by index.
	ByKeys(ctx context.Context, kind Kind, vats, kvks, ibans, emails []string) ([]Party, error)
	// ByName are the parties of kind whose name compares as name's
	// (NormName), read by index; suppliers only (ErrUnknownKind else).
	ByName(ctx context.Context, kind Kind, name string) ([]Party, error)
	// All are the parties of kind, for the duplicates list.
	All(ctx context.Context, kind Kind) ([]Party, error)
	// Bookings are the journal entries, not reversed, that name the party.
	Bookings(ctx context.Context, kind Kind, id string) ([]Booking, error)
}
