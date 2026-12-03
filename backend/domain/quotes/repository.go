package quotes

import (
	"context"
	"time"
)

// Summary is a quote as listed: totals without its lines.
type Summary struct {
	ID                  string
	Number              int64
	ReferenceText       string
	QuoteDate           time.Time
	ValidUntil          *time.Time
	Customer            *CustomerRef
	CurrencyCode        string
	DiscountBasisPoints int
	LineCount           int
	TotalMinorUnits     int64
	// SentAt is when the quote last went to its customer; nil when never.
	SentAt        *time.Time
	Answer        Answer
	LinkExpiresAt *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type ListFilter struct {
	// Search matches the reference text, the customer or the number (Q-0007 or just 7).
	Search string
	// Drafts nil lists every quote; true only drafts, false only final ones.
	Drafts *bool
	// Status nil lists every quote; else only those where it stands at Now.
	Status *Status
	Now    time.Time
	Limit  int
	Offset int
}

// IsDraft reports a quote not yet made final (see Quote.IsDraft).
func (s Summary) IsDraft() bool { return s.Number == 0 }

// Repository stores quotes. Create assigns ID; a quote is stored as a
// draft until Update saves it with a number from NextNumber. Numbers are
// never reused, even after a delete.
type Repository interface {
	Create(ctx context.Context, q *Quote) error
	NextNumber(ctx context.Context, tenantID string) (int64, error)
	FindByID(ctx context.Context, id string) (*Quote, error)
	List(ctx context.Context, filter ListFilter) ([]Summary, int64, error)
	// Update saves number, reference, dates, customer, discount, currency, lines and UpdatedAt.
	Update(ctx context.Context, q *Quote) error
	Delete(ctx context.Context, id string) error
}
