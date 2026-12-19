// Package parties finds customers and suppliers stored twice and merges
// them: before a source stores one (Finder), and afterwards, on the
// shop's click (Service.Duplicates, Service.Merge*).
package parties

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/parties"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/suppliers"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Finder finds, for a batch of customers or suppliers a source is about
// to store, those already stored (parties.MatchExisting): it reads the
// parties sharing one of the batch's strong keys once, by index.
type Finder struct {
	Kind  parties.Kind
	Store parties.Store
}

var _ dedupe.Finder[parties.Candidate] = Finder{}

func (f Finder) FindExisting(ctx context.Context, in []parties.Candidate) ([]dedupe.Match, error) {
	vats, kvks, ibans, emails := parties.LookupKeys(f.Kind, in)
	if len(vats)+len(kvks)+len(ibans)+len(emails) == 0 {
		return nil, nil
	}
	stored, err := f.Store.ByKeys(ctx, f.Kind, vats, kvks, ibans, emails)
	if err != nil {
		return nil, err
	}
	return parties.MatchExisting(f.Kind, in, stored), nil
}

// SameName are the parties here a candidate not stored yet has the name
// of, nothing else telling them apart (parties.SameName): suggestions for
// the shop to pick, never linked. Looked up by the name's index.
func (f Finder) SameName(ctx context.Context, c parties.Candidate) ([]parties.Party, error) {
	if parties.NormName(c.Name) == "" {
		return nil, nil
	}
	stored, err := f.Store.ByName(ctx, f.Kind, c.Name)
	if err != nil {
		return nil, err
	}
	return parties.SameName(c, stored), nil
}

// Customers is what merging needs of the customers.
type Customers interface {
	FindByID(ctx context.Context, id string) (*customers.Customer, error)
	customers.Merger
}

// Suppliers is what merging needs of the suppliers.
type Suppliers interface {
	FindByID(ctx context.Context, id string) (*suppliers.Supplier, error)
	suppliers.Merger
}

// Locks reads how far the books are locked.
type Locks interface {
	Lock(ctx context.Context) (periods.Lock, error)
}

type Deps struct {
	DB        *gorm.DB
	Store     parties.Store
	Customers Customers
	Suppliers Suppliers
	Locks     Locks
	Outbox    eventrecord.Enqueuer
}

type Service struct{ d Deps }

func NewService(d Deps) *Service { return &Service{d: d} }

// Duplicates lists the customers or suppliers that look stored twice,
// with what they share; read-only.
func (s *Service) Duplicates(ctx context.Context, kind parties.Kind) ([]parties.Pair, error) {
	if !kind.Valid() {
		return nil, parties.ErrUnknownKind
	}
	var all []parties.Party
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		var err error
		all, err = s.d.Store.All(ctx, kind)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listPartyDuplicates: %w", err)
	}
	return parties.Suspected(kind, all), nil
}

// maxRepostListed bounds the documents an event lists to post again; a
// merge touching more asks for every document to be looked at.
const maxRepostListed = 500

// merged records the merge: the removed one deleted (merged into keep),
// the kept one merged, with the documents to post again.
func (s *Service) merged(ctx context.Context, deleted, merged events.ActionType, keepID, dropID string, drop []parties.Booking,
	deletedData eventrecord.Data) error {
	deletedData["merged_into"] = keepID
	if err := eventrecord.Record(ctx, s.d.Outbox, deleted, dropID, deletedData); err != nil {
		return err
	}
	data := eventrecord.Data{"merged_id": dropID}
	if repost := parties.Repost(drop); len(repost) > maxRepostListed {
		data["repost_all"] = true
	} else if len(repost) > 0 {
		data["repost"] = repost
	}
	return eventrecord.Record(ctx, s.d.Outbox, merged, keepID, data)
}

// check refuses a merge that cannot post drop's entries again, or one of
// two shops (CheckPair, before drop's bookings are read).
func (s *Service) check(ctx context.Context, kind parties.Kind, keep, drop parties.Ref) ([]parties.Booking, error) {
	if err := parties.CheckPair(kind, keep, drop); err != nil {
		return nil, err
	}
	bookings, err := s.d.Store.Bookings(ctx, kind, drop.ID)
	if err != nil {
		return nil, err
	}
	lock, err := s.d.Locks.Lock(ctx)
	if err != nil {
		return nil, err
	}
	return bookings, parties.CheckMerge(kind, keep, drop, bookings, lock)
}

// MergeCustomers folds the customer dropID into keepID: keepID keeps its
// fields and fills its empty ones from dropID, takes over everything
// hanging on dropID, and dropID is deleted. The journal entries naming
// dropID are posted again (reversed, and posted naming keepID) by the
// posting consumer of customers.customer.merged; refused when one of them
// is in a locked period or typed in by hand.
func (s *Service) MergeCustomers(ctx context.Context, keepID, dropID string) error {
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		keep, err := s.d.Customers.FindByID(ctx, keepID)
		if err != nil {
			return err
		}
		drop, err := s.d.Customers.FindByID(ctx, dropID)
		if err != nil {
			return err
		}
		bookings, err := s.check(ctx, parties.Customer, parties.Ref{ID: keep.ID, TenantID: keep.TenantID}, parties.Ref{ID: drop.ID, TenantID: drop.TenantID})
		if err != nil {
			return err
		}
		m := keep.MergedWith(*drop)
		m.DateModified = time.Now().UTC()
		if err := s.d.Customers.Merge(ctx, &m, drop.ID); err != nil {
			return err
		}
		return s.merged(ctx, events.CustomerDeleted, events.CustomerMerged, keep.ID, drop.ID, bookings,
			eventrecord.Data{"woo_customer_id": drop.WooCustomerID})
	})
	if err != nil {
		return fmt.Errorf("mergeCustomers: %w", err)
	}
	return nil
}

// MergeSuppliers folds the supplier dropID into keepID, as MergeCustomers
// does for customers.
func (s *Service) MergeSuppliers(ctx context.Context, keepID, dropID string) error {
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		keep, err := s.d.Suppliers.FindByID(ctx, keepID)
		if err != nil {
			return err
		}
		drop, err := s.d.Suppliers.FindByID(ctx, dropID)
		if err != nil {
			return err
		}
		bookings, err := s.check(ctx, parties.Supplier, parties.Ref{ID: keep.ID, TenantID: keep.TenantID}, parties.Ref{ID: drop.ID, TenantID: drop.TenantID})
		if err != nil {
			return err
		}
		m := keep.MergedWith(*drop)
		m.UpdatedAt = time.Now().UTC()
		if err := s.d.Suppliers.Merge(ctx, &m, drop.ID); err != nil {
			return err
		}
		return s.merged(ctx, events.SupplierDeleted, events.SupplierMerged, keep.ID, drop.ID, bookings,
			eventrecord.Data{"name": drop.Name})
	})
	if err != nil {
		return fmt.Errorf("mergeSuppliers: %w", err)
	}
	return nil
}
