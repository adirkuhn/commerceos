// Package paymentmethods holds the use cases for a shop's payment
// methods: naming each code its orders carry and setting where its money
// goes.
package paymentmethods

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/paymentmethods"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Service keeps a shop's payment methods.
type Service struct {
	db     *gorm.DB
	repo   paymentmethods.Repository
	outbox eventrecord.Enqueuer
}

func NewService(db *gorm.DB, repo paymentmethods.Repository, outbox eventrecord.Enqueuer) *Service {
	return &Service{db: db, repo: repo, outbox: outbox}
}

// Entry is one payment method: as the shop set it (Saved) or only as its
// orders carry it, with how many orders did and when the last one was.
type Entry struct {
	paymentmethods.Method
	// Title is what the last order called it.
	Title    string
	Orders   int
	LastSeen *time.Time
	Saved    bool
	// Suggestion is where its money most likely goes, while the shop set
	// neither an account nor not paid at checkout.
	Suggestion *paymentmethods.Suggestion
}

// Overview is every payment method, by channel and code, the orders that
// carry none, and the accounts one can be paid into.
type Overview struct {
	Methods []Entry
	// WithoutMethod are the orders of each channel that carry no payment
	// method: not a method, so nothing to name or map.
	WithoutMethod []WithoutMethod
	Accounts      []paymentmethods.Account
}

// WithoutMethod is how many orders of a channel carry no payment method,
// and when the last one was placed.
type WithoutMethod struct {
	Channel  string
	Orders   int
	LastSeen *time.Time
}

// RecentOrders is how many of a method's last orders Method shows.
const RecentOrders = 3

// Detail is one method as the shop set it (Saved), or bare when it did
// not, with its last orders. No counts: a method's orders are counted on
// the list (Overview).
type Detail struct {
	paymentmethods.Method
	Saved  bool
	Recent []paymentmethods.RecentOrder
}

// Input is a method as the shop sets it, whole.
type Input struct {
	Channel           string
	Code              string
	Name              string
	Kind              string
	AccountID         *string
	NotPaidAtCheckout bool
}

// Ref names a method by its channel and code (any case).
type Ref struct {
	Channel string
	Code    string
}

// Overview is every method the shop set or its orders carry.
func (s *Service) Overview(ctx context.Context) (Overview, error) {
	var out Overview
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		var err error
		out, err = s.overview(ctx)
		return err
	})
	if err != nil {
		return out, fmt.Errorf("listPaymentMethods: %w", err)
	}
	return out, nil
}

// Method is code in channel, as the shop set it, with its last orders;
// ErrNotFound when it is not set and no order carries it.
func (s *Service) Method(ctx context.Context, channel, code string) (Detail, error) {
	var out Detail
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		set, err := s.repo.MethodFor(ctx, channel, code)
		if err != nil {
			return err
		}
		if out.Recent, err = s.repo.Recent(ctx, channel, code, RecentOrders); err != nil {
			return err
		}
		switch {
		case set != nil:
			out.Method, out.Saved = *set, true
		case len(out.Recent) == 0:
			return paymentmethods.ErrNotFound
		default:
			out.Method = paymentmethods.Method{Channel: strings.TrimSpace(channel), Code: strings.TrimSpace(code)}
		}
		return nil
	})
	if err != nil {
		return Detail{}, fmt.Errorf("getPaymentMethod: %w", err)
	}
	return out, nil
}

// Save sets each method given, whole, and unsets each of unset: back to
// never saved, only what its orders carry (undoing the first mapping of a
// new code). The others stay as they are. The event records each method
// that changed, as it was (nil: never saved) and as it is (nil: unset).
func (s *Service) Save(ctx context.Context, in []Input, unset []Ref) (Overview, error) {
	next := make([]paymentmethods.Method, 0, len(in))
	keys := map[string]bool{}
	for _, i := range in {
		m, err := paymentmethods.New(i.Channel, i.Code, i.Name, paymentmethods.Kind(i.Kind), i.AccountID, i.NotPaidAtCheckout)
		if err != nil {
			return Overview{}, fmt.Errorf("savePaymentMethods: %w", err)
		}
		if keys[m.Key()] {
			return Overview{}, fmt.Errorf("savePaymentMethods: %w", paymentmethods.ErrTwice)
		}
		keys[m.Key()] = true
		next = append(next, m)
	}
	gone := make([]paymentmethods.Method, 0, len(unset))
	for _, r := range unset {
		m, err := paymentmethods.New(r.Channel, r.Code, "", paymentmethods.KindNone, nil, false)
		if err != nil {
			return Overview{}, fmt.Errorf("savePaymentMethods: %w", err)
		}
		if keys[m.Key()] {
			return Overview{}, fmt.Errorf("savePaymentMethods: %w", paymentmethods.ErrTwice)
		}
		keys[m.Key()] = true
		gone = append(gone, m)
	}
	var out Overview
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		before, err := s.repo.Methods(ctx)
		if err != nil {
			return err
		}
		was := make(map[string]paymentmethods.Method, len(before))
		for _, m := range before {
			was[m.Key()] = m
		}
		changed := changedOf(was, next)
		removed := savedOf(was, gone)
		if len(changed) > 0 {
			if err := s.repo.Save(ctx, changed); err != nil {
				return err
			}
		}
		if len(removed) > 0 {
			if err := s.repo.Remove(ctx, removed); err != nil {
				return err
			}
		}
		if len(changed)+len(removed) > 0 {
			if err := s.record(ctx, was, changed, removed); err != nil {
				return err
			}
		}
		out, err = s.overview(ctx)
		return err
	})
	if err != nil {
		return out, fmt.Errorf("savePaymentMethods: %w", err)
	}
	return out, nil
}

// record raises settings.payment_methods.updated: the methods changed by
// name ("channel:code", the code in lower case), each as it was and is.
func (s *Service) record(ctx context.Context, was map[string]paymentmethods.Method, changed, removed []paymentmethods.Method) error {
	names := make([]string, 0, len(changed)+len(removed))
	changes := eventrecord.NewChanges()
	for _, m := range changed {
		name := m.Channel + ":" + strings.ToLower(m.Code)
		names = append(names, name)
		var before any
		if o, ok := was[m.Key()]; ok {
			before = snapshot(o)
		}
		changes.Set(name, before, snapshot(m))
	}
	for _, m := range removed {
		name := m.Channel + ":" + strings.ToLower(m.Code)
		names = append(names, name)
		changes.Set(name, snapshot(m), nil)
	}
	slices.Sort(names)
	return eventrecord.Record(ctx, s.outbox, events.PaymentMethodsUpdated, tenant.IDFromContext(ctx),
		eventrecord.Data{"changed": names}, changes)
}

// snapshot is what the shop set for a method, for its event.
func snapshot(m paymentmethods.Method) map[string]any {
	var account any
	if m.AccountID != nil {
		account = *m.AccountID
	}
	return map[string]any{"name": m.Name, "kind": string(m.Kind), "account_id": account, "not_paid_at_checkout": m.NotPaidAtCheckout}
}

// savedOf is each of refs the shop saved, as saved.
func savedOf(was map[string]paymentmethods.Method, refs []paymentmethods.Method) []paymentmethods.Method {
	var out []paymentmethods.Method
	for _, r := range refs {
		if m, ok := was[r.Key()]; ok {
			out = append(out, m)
		}
	}
	return out
}

// changedOf is each of next that is new or differs from how it was set.
func changedOf(was map[string]paymentmethods.Method, next []paymentmethods.Method) []paymentmethods.Method {
	var out []paymentmethods.Method
	for _, m := range next {
		o, ok := was[m.Key()]
		if ok && o.Name == m.Name && o.Kind == m.Kind && o.NotPaidAtCheckout == m.NotPaidAtCheckout && equalID(o.AccountID, m.AccountID) {
			continue
		}
		out = append(out, m)
	}
	return out
}

func equalID(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func (s *Service) overview(ctx context.Context) (Overview, error) {
	set, err := s.repo.Methods(ctx)
	if err != nil {
		return Overview{}, err
	}
	seen, err := s.repo.Seen(ctx)
	if err != nil {
		return Overview{}, err
	}
	accounts, err := s.repo.Accounts(ctx)
	if err != nil {
		return Overview{}, err
	}
	byKey := map[string]int{}
	entries := make([]Entry, 0, len(set)+len(seen))
	for _, m := range set {
		byKey[m.Key()] = len(entries)
		entries = append(entries, Entry{Method: m, Saved: true})
	}
	without := []WithoutMethod{}
	for _, o := range seen {
		if strings.TrimSpace(o.Code) == "" {
			without = addWithout(without, o)
			continue
		}
		key := paymentmethods.KeyOf(o.Channel, o.Code)
		i, ok := byKey[key]
		if !ok {
			i = len(entries)
			byKey[key] = i
			entries = append(entries, Entry{Method: paymentmethods.Method{Channel: o.Channel, Code: o.Code}})
		}
		last := o.LastSeen
		entries[i].Title, entries[i].Orders, entries[i].LastSeen = o.Title, o.Orders, &last
	}
	for i, e := range entries {
		if e.AccountID == nil && !e.NotPaidAtCheckout {
			entries[i].Suggestion = paymentmethods.Suggest(e.Channel, e.Code, accounts)
		}
	}
	slices.SortStableFunc(entries, func(a, b Entry) int {
		if c := strings.Compare(a.Channel, b.Channel); c != 0 {
			return c
		}
		return strings.Compare(strings.ToLower(a.Code), strings.ToLower(b.Code))
	})
	if accounts == nil {
		accounts = []paymentmethods.Account{}
	}
	return Overview{Methods: entries, WithoutMethod: without, Accounts: accounts}, nil
}

// addWithout counts o's orders, which carry no method, to their channel.
func addWithout(list []WithoutMethod, o paymentmethods.Seen) []WithoutMethod {
	last := o.LastSeen
	for i, w := range list {
		if w.Channel == o.Channel {
			list[i].Orders += o.Orders
			if w.LastSeen == nil || last.After(*w.LastSeen) {
				list[i].LastSeen = &last
			}
			return list
		}
	}
	return append(list, WithoutMethod{Channel: o.Channel, Orders: o.Orders, LastSeen: &last})
}
