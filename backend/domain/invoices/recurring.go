package invoices

import (
	"context"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrRecurringNotFound      = errs.New("RECURRING_INVOICE_NOT_FOUND", "recurring invoice not found")
	ErrRecurringNeedsCustomer = errs.New("RECURRING_INVOICE_CUSTOMER_REQUIRED", "a recurring invoice is for a customer")
	ErrRecurringNoLines       = errs.New("RECURRING_INVOICE_NO_LINES", "a recurring invoice needs at least one line")
	ErrRecurringLine          = errs.New("RECURRING_INVOICE_LINE_INCOMPLETE", "every line needs a description, a quantity and a VAT code")
	ErrRecurringFrequency     = errs.New("RECURRING_INVOICE_FREQUENCY", "repeat every 1 to 52 weeks, months, quarters or years")
	ErrRecurringStartsToday   = errs.New("RECURRING_INVOICE_START_TOMORROW", "a recurring invoice starts tomorrow at the earliest")
	ErrRecurringEndsBefore    = errs.New("RECURRING_INVOICE_ENDS_BEFORE_START", "a recurring invoice cannot end before it starts")
	ErrAutoSendNeedsEmail     = errs.New("RECURRING_INVOICE_SEND_NEEDS_EMAIL", "sending by itself needs the customer's email address")
)

// Unit is what a recurring invoice repeats by.
type Unit string

const (
	Week    Unit = "week"
	Month   Unit = "month"
	Quarter Unit = "quarter"
	Year    Unit = "year"
)

// RecurringLine is one line every invoice it makes gets.
type RecurringLine struct {
	Description    string
	QuantityMilli  int64
	UnitPriceMinor int64
	VATCodeID      *string
	// LedgerAccountID is the line's category (a revenue account); nil
	// books it to the sales account.
	LedgerAccountID *string
}

// Recurring makes the same invoice for a customer on a schedule: every
// Every Units from StartDate, until EndDate when set. What it makes are
// real invoices, issued and numbered on their date -- never drafts --
// and, with AutoSend, emailed to the customer. NextDate is the date of
// the next one; a paused one (Active false) makes none.
type Recurring struct {
	ID         string
	TenantID   string
	CustomerID string
	// CustomerName is filled in when read, for display.
	CustomerName     string
	Reference        string
	Currency         string
	PricesIncludeTax bool
	Language         string
	// PaymentTermDays nil takes the customer's, then the workflow's.
	PaymentTermDays *int
	// WorkflowID nil takes the customer's, then the shop's default.
	WorkflowID *string
	Notes      string
	// LayoutID nil prints in the default invoice layout.
	LayoutID  *string
	Lines     []RecurringLine
	Every     int
	Unit      Unit
	StartDate time.Time
	NextDate  time.Time
	EndDate   *time.Time
	AutoSend  bool
	Active    bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// RecurringInput is a recurring invoice's editable content.
type RecurringInput struct {
	CustomerID       string
	Reference        string
	Currency         string
	PricesIncludeTax bool
	Language         string
	PaymentTermDays  *int
	WorkflowID       *string
	Notes            string
	LayoutID         *string
	Lines            []RecurringLine
	Every            int
	Unit             Unit
	StartDate        time.Time
	EndDate          *time.Time
	AutoSend         bool
}

// NewRecurring starts a schedule on StartDate, which is tomorrow at the
// earliest. customerEmail is where AutoSend would send to.
func NewRecurring(tenantID string, in RecurringInput, customerEmail string, now time.Time) (*Recurring, error) {
	r := &Recurring{TenantID: tenantID, Active: true, CreatedAt: now}
	if err := r.Revise(in, customerEmail, now); err != nil {
		return nil, err
	}
	return r, nil
}

// Revise replaces the content. A new start date (tomorrow at the
// earliest) starts the schedule again from it; otherwise the next date
// stays. Refused content changes nothing.
func (r *Recurring) Revise(in RecurringInput, customerEmail string, now time.Time) error {
	start := dateOf(in.StartDate)
	restart := r.NextDate.IsZero() || !start.Equal(r.StartDate)
	switch {
	case strings.TrimSpace(in.CustomerID) == "":
		return ErrRecurringNeedsCustomer
	case len(in.Lines) == 0:
		return ErrRecurringNoLines
	case len(in.Lines) > MaxLines:
		return ErrTooManyLines
	case in.Every < 1 || in.Every > 52 || (in.Unit != Week && in.Unit != Month && in.Unit != Quarter && in.Unit != Year):
		return ErrRecurringFrequency
	case restart && !start.After(dateOf(now)):
		return ErrRecurringStartsToday
	case in.EndDate != nil && dateOf(*in.EndDate).Before(start):
		return ErrRecurringEndsBefore
	case in.PaymentTermDays != nil && (*in.PaymentTermDays < 0 || *in.PaymentTermDays > MaxPaymentTermDays):
		return ErrInvalidPaymentTerm
	case in.AutoSend && strings.TrimSpace(customerEmail) == "":
		return ErrAutoSendNeedsEmail
	}
	lines := make([]RecurringLine, len(in.Lines))
	for i, l := range in.Lines {
		l.Description = strings.TrimSpace(l.Description)
		if l.Description == "" || l.QuantityMilli == 0 || l.VATCodeID == nil || *l.VATCodeID == "" {
			return ErrRecurringLine
		}
		lines[i] = l
	}
	r.CustomerID, r.Reference, r.Currency, r.PricesIncludeTax = in.CustomerID, strings.TrimSpace(in.Reference), in.Currency, in.PricesIncludeTax
	r.Language, r.PaymentTermDays, r.WorkflowID, r.Notes, r.LayoutID = in.Language, in.PaymentTermDays, in.WorkflowID, strings.TrimSpace(in.Notes), in.LayoutID
	r.Lines, r.Every, r.Unit, r.AutoSend = lines, in.Every, in.Unit, in.AutoSend
	if in.EndDate != nil {
		end := dateOf(*in.EndDate)
		r.EndDate = &end
	} else {
		r.EndDate = nil
	}
	if restart {
		r.StartDate, r.NextDate = start, start
	}
	r.UpdatedAt = now
	return nil
}

// Ended reports a schedule past its end date: it makes no more.
func (r Recurring) Ended() bool { return r.EndDate != nil && r.NextDate.After(*r.EndDate) }

// Due reports an invoice to make on or before today.
func (r Recurring) Due(today time.Time) bool {
	return r.Active && !r.Ended() && !r.NextDate.After(dateOf(today))
}

// Advance moves NextDate to the occurrence after it. Occurrences count
// from StartDate, so a schedule on the 31st makes its invoices on the
// last day of shorter months and on the 31st again after.
func (r *Recurring) Advance() {
	for k := 1; ; k++ {
		if next := r.occurrence(k); next.After(r.NextDate) {
			r.NextDate = next
			return
		}
	}
}

func (r Recurring) occurrence(k int) time.Time {
	n := k * r.Every
	switch r.Unit {
	case Week:
		return r.StartDate.AddDate(0, 0, 7*n)
	case Quarter:
		return addMonths(r.StartDate, 3*n)
	case Year:
		return addMonths(r.StartDate, 12*n)
	}
	return addMonths(r.StartDate, n)
}

// addMonths keeps the day of the month, or the month's last day when it
// is shorter.
func addMonths(t time.Time, months int) time.Time {
	first := time.Date(t.Year(), t.Month()+time.Month(months), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	return time.Date(first.Year(), first.Month(), min(t.Day(), last), 0, 0, 0, 0, time.UTC)
}

// DraftLines are the lines of the invoice it makes.
func (r Recurring) DraftLines() []Line {
	out := make([]Line, len(r.Lines))
	for i, l := range r.Lines {
		out[i] = Line{Position: i, Description: l.Description, QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor, VATCodeID: l.VATCodeID,
			LedgerAccountID: l.LedgerAccountID}
	}
	return out
}

// RecurringRepository stores schedules. ListDue is across every shop (the
// scheduler's run); the rest are the current shop's.
type RecurringRepository interface {
	Create(ctx context.Context, r *Recurring) error
	Get(ctx context.Context, id string) (*Recurring, error)
	List(ctx context.Context) ([]Recurring, error)
	Update(ctx context.Context, r *Recurring) error
	Delete(ctx context.Context, id string) error
	ListDue(ctx context.Context, today time.Time) ([]Recurring, error)
}
