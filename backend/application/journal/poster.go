// Package journal holds the use cases of the shop's books: posting and
// reversing journal entries, the opening balance, and reading the journal,
// an account's lines and the trial balance.
package journal

import (
	"context"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Accounts lists the shop's ledger accounts; ledger.Repository is one.
type Accounts interface {
	List(ctx context.Context) ([]ledger.Account, error)
}

// Locks reads how far the books are locked (periods.Store).
type Locks interface {
	Lock(ctx context.Context) (periods.Lock, error)
}

// Poster posts and reverses entries inside the caller's tenant
// transaction. Every posting -- by hand or from a document -- goes
// through it, so each one is checked against the accounts and the
// period lock, and raises its event.
type Poster struct {
	store    journal.Store
	accounts Accounts
	locks    Locks
	outbox   eventrecord.Enqueuer
	now      func() time.Time
}

func NewPoster(store journal.Store, accounts Accounts, locks Locks, outbox eventrecord.Enqueuer) *Poster {
	return &Poster{store: store, accounts: accounts, locks: locks, outbox: outbox, now: time.Now}
}

// Lock is how far the books are locked.
func (p *Poster) Lock(ctx context.Context) (periods.Lock, error) {
	l, err := p.locks.Lock(ctx)
	if err != nil {
		return periods.Lock{}, fmt.Errorf("post: lock: %w", err)
	}
	return l, nil
}

func (p *Poster) checkLock(ctx context.Context, date time.Time, closing bool) error {
	l, err := p.Lock(ctx)
	if err != nil {
		return err
	}
	return l.Check(date, closing)
}

// WithClock sets what "now" is, for tests.
func (p *Poster) WithClock(now func() time.Time) *Poster {
	p.now = now
	return p
}

// Post checks d and posts it. A document's entry is posted once per
// source version: posting the same version again returns the entry
// already there.
func (p *Poster) Post(ctx context.Context, d journal.Draft) (*journal.Entry, error) {
	if d.Source != nil {
		existing, err := p.store.FindBySource(ctx, *d.Source)
		if err != nil {
			return nil, fmt.Errorf("post: find by source: %w", err)
		}
		if existing != nil {
			return existing, nil
		}
	}
	e, err := journal.NewEntry(tenant.IDFromContext(ctx), d, p.now().UTC())
	if err != nil {
		return nil, err
	}
	if err := p.checkAccounts(ctx, e.Lines); err != nil {
		return nil, err
	}
	if err := p.checkLock(ctx, e.Date, e.Kind == journal.KindClosing); err != nil {
		return nil, err
	}
	if err := p.store.Insert(ctx, e); err != nil {
		return nil, fmt.Errorf("post: %w", err)
	}
	data := eventrecord.Data{"kind": string(e.Kind), "entry_date": e.Date.Format(time.DateOnly),
		"lines": len(e.Lines), "total_minor_units": e.Total()}
	if e.Source != nil {
		data["source_type"] = e.Source.Type
	}
	if err := eventrecord.Record(ctx, p.outbox, events.JournalEntryPosted, e.ID, data); err != nil {
		return nil, err
	}
	return e, nil
}

func (p *Poster) checkAccounts(ctx context.Context, lines []journal.Line) error {
	list, err := p.accounts.List(ctx)
	if err != nil {
		return fmt.Errorf("post: accounts: %w", err)
	}
	if len(list) == 0 {
		return ledger.ErrNotSetUp
	}
	known := make(map[string]bool, len(list))
	for _, a := range list {
		known[a.ID] = true
	}
	for _, l := range lines {
		if !known[l.AccountID] {
			return journal.ErrUnknownAccount
		}
	}
	return nil
}

// Reverse cancels entry id with a reversal dated date.
func (p *Poster) Reverse(ctx context.Context, id string, date time.Time) (*journal.Entry, error) {
	e, err := p.store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return p.reverse(ctx, e, date)
}

func (p *Poster) reverse(ctx context.Context, e *journal.Entry, date time.Time) (*journal.Entry, error) {
	r, err := e.Reverse(date, p.now().UTC())
	if err != nil {
		return nil, err
	}
	if err := p.checkLock(ctx, r.Date, e.Kind == journal.KindClosing); err != nil {
		return nil, err
	}
	if err := p.store.Insert(ctx, r); err != nil {
		return nil, fmt.Errorf("reverse: %w", err)
	}
	if err := eventrecord.Record(ctx, p.outbox, events.JournalEntryReversed, e.ID, eventrecord.Data{
		"reversal_id": r.ID, "entry_date": r.Date.Format(time.DateOnly), "kind": string(e.Kind),
	}); err != nil {
		return nil, err
	}
	return r, nil
}
