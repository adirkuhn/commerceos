package oms

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// MaxDraftBytes caps a draft's content: a 500-line order form is well
// under it.
const MaxDraftBytes = 256 << 10

var (
	ErrDraftNotFound = errs.New("SALES_ORDER_DRAFT_NOT_FOUND", "draft order not found")
	ErrDraftContent  = errs.New("SALES_ORDER_DRAFT_CONTENT", "a draft order is saved as a JSON object")
	ErrDraftTooLarge = errs.New("SALES_ORDER_DRAFT_TOO_LARGE", "the draft order is too large to save")
	// ErrOrderDraftNotYours: the caller may change only their own drafts
	// (they hold "create orders", not the drafts' own rules) (#231).
	ErrOrderDraftNotYours = errs.New("SALES_ORDER_DRAFT_NOT_YOURS", "you can change only the draft orders you started")
)

// OrderDraft is a sales order being written by hand, saved as it is
// typed. It is not a sales order: it has no number, takes no stock, and
// nothing that reads orders (picking, channels, reports) sees it. Content
// is the order form as it stands -- possibly incomplete -- in the shape
// creating an order takes; confirming the draft creates the order and
// removes the draft in one step.
type OrderDraft struct {
	ID        string
	TenantID  string
	Content   json.RawMessage
	CreatedBy string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// OrderDraftSummary is what a list of drafts shows, read from the content.
type OrderDraftSummary struct {
	CustomerName    string
	CurrencyCode    string
	TotalMinorUnits int64
	LineCount       int
}

func NewOrderDraft(tenantID, createdBy string, content json.RawMessage, now time.Time) (*OrderDraft, error) {
	if err := checkDraftContent(content); err != nil {
		return nil, err
	}
	return &OrderDraft{TenantID: tenantID, CreatedBy: createdBy, Content: content, CreatedAt: now, UpdatedAt: now}, nil
}

// MayChange: whether the caller may change or discard the draft. One who
// may change only their own records (tenant.OwnRecordsOnly) may change
// only a draft they started.
func (d OrderDraft) MayChange(userID string, ownRecordsOnly bool) error {
	if ownRecordsOnly && (userID == "" || d.CreatedBy != userID) {
		return ErrOrderDraftNotYours
	}
	return nil
}

// Revise replaces the draft's content; refused content changes nothing.
func (d *OrderDraft) Revise(content json.RawMessage, now time.Time) error {
	if err := checkDraftContent(content); err != nil {
		return err
	}
	d.Content, d.UpdatedAt = content, now
	return nil
}

func checkDraftContent(content json.RawMessage) error {
	if len(content) > MaxDraftBytes {
		return ErrDraftTooLarge
	}
	dec := json.NewDecoder(bytes.NewReader(content))
	var obj map[string]json.RawMessage
	if err := dec.Decode(&obj); err != nil || obj == nil || dec.More() {
		return ErrDraftContent
	}
	return nil
}

// Summary reads who the draft is for and what it comes to. Fields of an
// unexpected type read as empty: a draft is allowed to be half-typed.
func (d OrderDraft) Summary() OrderDraftSummary {
	var c struct {
		Billing   json.RawMessage `json:"billing"`
		Currency  json.RawMessage `json:"currency_code"`
		Total     json.RawMessage `json:"total_minor_units"`
		LineItems json.RawMessage `json:"line_items"`
	}
	_ = json.Unmarshal(d.Content, &c)
	var s OrderDraftSummary
	var billing struct {
		Company   string `json:"company"`
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
		Email     string `json:"email"`
	}
	if json.Unmarshal(c.Billing, &billing) == nil {
		s.CustomerName = firstNonEmpty(billing.Company, strings.TrimSpace(billing.FirstName+" "+billing.LastName), billing.Email)
	}
	_ = json.Unmarshal(c.Currency, &s.CurrencyCode)
	_ = json.Unmarshal(c.Total, &s.TotalMinorUnits)
	var lines []json.RawMessage
	if json.Unmarshal(c.LineItems, &lines) == nil {
		s.LineCount = len(lines)
	}
	return s
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

// OrderDraftRepository stores drafts; Create assigns ID. List is newest
// change first.
type OrderDraftRepository interface {
	Create(ctx context.Context, d *OrderDraft) error
	FindByID(ctx context.Context, id string) (*OrderDraft, error)
	List(ctx context.Context, limit int) ([]OrderDraft, error)
	Update(ctx context.Context, d *OrderDraft) error
	Delete(ctx context.Context, id string) error
}
