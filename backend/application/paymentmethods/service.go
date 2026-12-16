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

// Overview is every payment method, by channel and code, and the accounts
// one can be paid into.
type Overview struct {
	Methods  []Entry
	Accounts []paymentmethods.Account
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

// Save sets each method given, whole; the others stay as they are.
func (s *Service) Save(ctx context.Context, in []Input) (Overview, error) {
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
	var out Overview
	err := tenant.WithTenant(ctx, s.db, func(ctx context.Context) error {
		before, err := s.repo.Methods(ctx)
		if err != nil {
			return err
		}
		changed := changedOf(before, next)
		if len(changed) > 0 {
			if err := s.repo.Save(ctx, changed); err != nil {
				return err
			}
			names := make([]string, len(changed))
			for i, m := range changed {
				names[i] = m.Channel + ":" + strings.ToLower(m.Code)
			}
			slices.Sort(names)
			if err := eventrecord.Record(ctx, s.outbox, events.PaymentMethodsUpdated, tenant.IDFromContext(ctx),
				eventrecord.Data{"changed": names}); err != nil {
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

// changedOf is each of next that is new or differs from how it was set.
func changedOf(before, next []paymentmethods.Method) []paymentmethods.Method {
	was := make(map[string]paymentmethods.Method, len(before))
	for _, m := range before {
		was[m.Key()] = m
	}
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
	for _, o := range seen {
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
	return Overview{Methods: entries, Accounts: accounts}, nil
}
