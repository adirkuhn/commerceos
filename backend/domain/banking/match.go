package banking

import (
	"context"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/bank"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/invoices"
)

var (
	ErrLinkZero            = errs.New("BANK_LINK_ZERO", "a match needs an amount other than zero")
	ErrLinkSign            = errs.New("BANK_LINK_SIGN", "a match goes the same way as the transaction: money in pays a sales invoice or is a supplier's refund, money out pays an incoming document or refunds a customer")
	ErrLinkTooMuch         = errs.New("BANK_LINK_TOO_MUCH", "the matches would add up to more than the transaction")
	ErrAllocationTarget    = errs.New("BANK_ALLOCATION_TARGET", "book it on either a category or another account")
	ErrTransferSameAccount = errs.New("BANK_TRANSFER_SAME_ACCOUNT", "a transfer goes to another account than the transaction's own")
	ErrRuleRequired        = errs.New("BANK_ALLOCATION_RULE_REQUIRED", "a match made by a rule names the rule")
	ErrNoteTooLong         = errs.New("BANK_ALLOCATION_NOTE_TOO_LONG", "a note is at most 200 characters")
	ErrLinkNotFound        = errs.New("BANK_LINK_NOT_FOUND", "match not found")
	ErrTargetNotOpen       = errs.New("BANK_LINK_TARGET_NOT_OPEN", "the invoice or document cannot take this payment")
	ErrCurrencyDiffers     = errs.New("BANK_LINK_CURRENCY_DIFFERS", "the invoice or document is in another currency than the account")
	ErrRuleName            = errs.New("BANK_RULE_NAME_REQUIRED", "a rule needs a name of at most 80 characters")
	ErrRuleNameTaken       = errs.New("BANK_RULE_NAME_TAKEN", "another rule already has this name")
	ErrRuleNoCondition     = errs.New("BANK_RULE_NO_CONDITION", "a rule needs at least one condition")
	ErrRuleTarget          = errs.New("BANK_RULE_TARGET", "a rule books on either a category or another account")
	ErrRuleDirection       = errs.New("BANK_RULE_DIRECTION", "a rule's direction is in, out or either")
	ErrRuleAmounts         = errs.New("BANK_RULE_AMOUNTS", "a rule's amounts are zero or more, the lowest first")
	ErrRuleTextTooLong     = errs.New("BANK_RULE_TEXT_TOO_LONG", "a rule's texts are at most 100 characters")
	ErrRuleNotFound        = errs.New("BANK_RULE_NOT_FOUND", "rule not found")
	ErrSearchTarget        = errs.New("BANK_SEARCH_TARGET", "name either a sales invoice or an incoming document to find its payment for")
)

// MatchState is how far a transaction is matched, worked out from what
// points at it.
type MatchState string

const (
	Unmatched MatchState = "unmatched"
	Partly    MatchState = "partly"
	Matched   MatchState = "matched"
)

// Via says how a match was made.
type Via string

const (
	ViaManual Via = "manual"
	ViaAuto   Via = "auto"
	ViaRule   Via = "rule"
)

// State is a transaction's match state; linked has the transaction's
// sign.
func State(amount, linked int64) MatchState {
	switch {
	case linked == 0:
		return Unmatched
	case linked == amount:
		return Matched
	default:
		return Partly
	}
}

// CheckLink checks that add (with the transaction's sign) fits in what
// is still open of amount, linked being what is matched already.
func CheckLink(amount, linked, add int64) error {
	switch {
	case add == 0:
		return ErrLinkZero
	case (add > 0) != (amount > 0):
		return ErrLinkSign
	case abs(linked+add) > abs(amount):
		return ErrLinkTooMuch
	}
	return nil
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

// Allocation books part of a transaction on a ledger category, or moves
// it from or to another account of the shop.
type Allocation struct {
	ID               string
	TenantID         string
	TransactionID    string
	AmountMinor      int64
	LedgerAccountID  *string
	CounterAccountID *string
	Note             string
	Via              Via
	RuleID           *string
	CreatedBy        *string
	CreatedAt        time.Time
}

// AllocationInput is an allocation as asked for.
type AllocationInput struct {
	AmountMinor      int64
	LedgerAccountID  *string
	CounterAccountID *string
	Note             string
}

// NewAllocation checks an allocation of t, linked being what is matched
// of t already.
func NewAllocation(t Transaction, linked int64, in AllocationInput, via Via, ruleID *string) (*Allocation, error) {
	ledger, counter := nonEmpty(in.LedgerAccountID), nonEmpty(in.CounterAccountID)
	note := strings.TrimSpace(in.Note)
	switch {
	case (ledger == nil) == (counter == nil):
		return nil, ErrAllocationTarget
	case counter != nil && *counter == t.AccountID:
		return nil, ErrTransferSameAccount
	case via == ViaRule && ruleID == nil:
		return nil, ErrRuleRequired
	case utf8.RuneCountInString(note) > 200:
		return nil, ErrNoteTooLong
	}
	if err := CheckLink(t.AmountMinor, linked, in.AmountMinor); err != nil {
		return nil, err
	}
	if via != ViaRule {
		ruleID = nil
	}
	return &Allocation{
		TenantID: t.TenantID, TransactionID: t.ID, AmountMinor: in.AmountMinor,
		LedgerAccountID: ledger, CounterAccountID: counter, Note: note, Via: via, RuleID: ruleID,
	}, nil
}

func nonEmpty(s *string) *string {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil
	}
	return s
}

// FindRFs returns the valid ISO 11649 references a text holds, whatever
// their case and spacing.
func FindRFs(text string) []string {
	var b strings.Builder
	for _, r := range strings.ToUpper(text) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	s := b.String()
	seen := map[string]bool{}
	var out []string
	for i := strings.Index(s, "RF"); i >= 0; {
		for n := 5; n <= 25 && i+n <= len(s); n++ {
			ref := s[i : i+n]
			if !seen[ref] && invoices.ValidRF(ref) {
				seen[ref] = true
				out = append(out, ref)
			}
		}
		next := strings.Index(s[i+2:], "RF")
		if next < 0 {
			break
		}
		i += 2 + next
	}
	return out
}

// Rule is one of the shop's own rules: a transaction that fits its
// conditions is suggested for (or, with Auto, booked on) its category or
// transfer account.
type Rule struct {
	ID                   string
	TenantID             string
	Name                 string
	Position             int
	Active               bool
	Direction            string
	CounterpartyContains string
	CounterpartyIBAN     string
	DescriptionContains  string
	MinAmountMinor       *int64
	MaxAmountMinor       *int64
	LedgerAccountID      *string
	CounterAccountID     *string
	Auto                 bool
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// RuleInput is a rule as typed.
type RuleInput struct {
	Name                 string
	Position             int
	Active               bool
	Direction            string
	CounterpartyContains string
	CounterpartyIBAN     string
	DescriptionContains  string
	MinAmountMinor       *int64
	MaxAmountMinor       *int64
	LedgerAccountID      *string
	CounterAccountID     *string
	Auto                 bool
}

func NewRule(tenantID string, in RuleInput, now time.Time) (*Rule, error) {
	r := &Rule{TenantID: tenantID, CreatedAt: now}
	if err := r.Revise(in, now); err != nil {
		return nil, err
	}
	return r, nil
}

// Revise replaces the rule's content; on an invalid input it is left as
// it was.
func (r *Rule) Revise(in RuleInput, now time.Time) error {
	name := strings.TrimSpace(in.Name)
	party, desc := strings.TrimSpace(in.CounterpartyContains), strings.TrimSpace(in.DescriptionContains)
	iban := bank.NormalizeIBAN(in.CounterpartyIBAN)
	ledger, counter := nonEmpty(in.LedgerAccountID), nonEmpty(in.CounterAccountID)
	switch {
	case name == "" || utf8.RuneCountInString(name) > maxName:
		return ErrRuleName
	case in.Direction != "" && in.Direction != "in" && in.Direction != "out":
		return ErrRuleDirection
	case utf8.RuneCountInString(party) > 100 || utf8.RuneCountInString(desc) > 100:
		return ErrRuleTextTooLong
	case iban != "" && !bank.ValidIBAN(iban):
		return ErrInvalidIBAN
	case (in.MinAmountMinor != nil && *in.MinAmountMinor < 0) || (in.MaxAmountMinor != nil && *in.MaxAmountMinor < 0) ||
		(in.MinAmountMinor != nil && in.MaxAmountMinor != nil && *in.MinAmountMinor > *in.MaxAmountMinor):
		return ErrRuleAmounts
	case party == "" && iban == "" && desc == "" && in.MinAmountMinor == nil && in.MaxAmountMinor == nil:
		return ErrRuleNoCondition
	case (ledger == nil) == (counter == nil):
		return ErrRuleTarget
	}
	r.Name, r.Position, r.Active, r.Direction = name, in.Position, in.Active, in.Direction
	r.CounterpartyContains, r.CounterpartyIBAN, r.DescriptionContains = party, iban, desc
	r.MinAmountMinor, r.MaxAmountMinor = in.MinAmountMinor, in.MaxAmountMinor
	r.LedgerAccountID, r.CounterAccountID, r.Auto, r.UpdatedAt = ledger, counter, in.Auto, now
	return nil
}

// Matches reports whether an active rule's conditions all fit t.
func (r Rule) Matches(t Transaction) bool {
	amount := abs(t.AmountMinor)
	switch {
	case !r.Active:
		return false
	case r.Direction == "in" && t.AmountMinor < 0, r.Direction == "out" && t.AmountMinor > 0:
		return false
	case r.CounterpartyIBAN != "" && r.CounterpartyIBAN != bank.NormalizeIBAN(t.CounterpartyIBAN):
		return false
	case r.CounterpartyContains != "" && !containsFold(t.CounterpartyName, r.CounterpartyContains):
		return false
	case r.DescriptionContains != "" && !containsFold(t.Description, r.DescriptionContains):
		return false
	case r.MinAmountMinor != nil && amount < *r.MinAmountMinor, r.MaxAmountMinor != nil && amount > *r.MaxAmountMinor:
		return false
	}
	return true
}

func containsFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

// FirstRule is the rule that applies to t: the first that fits, by
// position then name.
func FirstRule(rules []Rule, t Transaction) *Rule {
	sorted := append([]Rule(nil), rules...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Position != sorted[j].Position {
			return sorted[i].Position < sorted[j].Position
		}
		return sorted[i].Name < sorted[j].Name
	})
	for i := range sorted {
		if sorted[i].Matches(t) {
			return &sorted[i]
		}
	}
	return nil
}

// Target is what a transaction can pay.
type Target string

const (
	TargetInvoice  Target = "invoice"
	TargetIncoming Target = "incoming"
)

// Candidate is an open sales invoice or incoming document a transaction
// might pay. OpenMinor is what is still to be paid, as a positive amount.
type Candidate struct {
	Kind      Target
	ID        string
	Number    string
	Reference string
	RF        string
	OpenMinor int64
	Currency  string
	DueDate   *time.Time
	// Date is the document's own date (an invoice's issue date, an
	// incoming document's document date): a transaction near it counts as
	// near too, as many pay on the day they get the document.
	Date      *time.Time
	PartyName string
	PartyIBAN string
	// Refund is money going back: a sales invoice the customer is owed
	// money on (paid by money out), or an incoming document the supplier
	// owes money on (paid by money in). OpenMinor is still positive.
	Refund bool
	// Batch is the downloaded payment batch an incoming document is in,
	// not seen on the bank yet; nil when none.
	Batch *CandidateBatch
}

// CandidateBatch is a payment batch item a candidate is paid by.
type CandidateBatch struct {
	BatchID       string
	ItemID        string
	ItemAmount    int64
	ExecutionDate time.Time
}

// MoneyIn reports whether a match with c is money coming in.
func (c Candidate) MoneyIn() bool { return (c.Kind == TargetInvoice) != c.Refund }

// Reason says why a candidate is suggested.
type Reason string

const (
	ReasonRF     Reason = "rf"
	ReasonNumber Reason = "number"
	ReasonAmount Reason = "amount"
	ReasonIBAN   Reason = "iban"
	ReasonName   Reason = "name"
	ReasonDate   Reason = "date"
	ReasonBatch  Reason = "batch"
)

// Suggestion is a candidate with how well it fits and why.
type Suggestion struct {
	Candidate
	Score   int
	Reasons []Reason
	// Best marks the one suggestion that clearly stands out (see
	// clearBest); the others are only other possibilities.
	Best bool
	// dateNear is whether the document is due within a week of the
	// transaction's day.
	dateNear bool
}

func (s Suggestion) has(r Reason) bool {
	for _, x := range s.Reasons {
		if x == r {
			return true
		}
	}
	return false
}

// named reports whether the transaction's text names the document: its
// RF reference or its number.
func (s Suggestion) named() bool { return s.has(ReasonRF) || s.has(ReasonNumber) }

// strength is how sure a suggestion is, beyond its points: 2 when the
// text names the document and the amount is exactly what is open of it,
// 1 when the amount is exact and either the counterparty's account is the
// party's, or the name is the party's and the document is due within a
// week (a card payment in a shop carries nothing more), else 0. A payment
// batch item of just this amount counts as the exact amount.
func (s Suggestion) strength() int {
	exact := s.has(ReasonAmount) || s.has(ReasonBatch)
	switch {
	case exact && s.named():
		return 2
	case exact && s.has(ReasonIBAN), exact && s.has(ReasonName) && s.dateNear:
		return 1
	}
	return 0
}

// clearBest is the index of the suggestion that clearly stands out of
// ranked (best first, as Suggest sorts), -1 when none does: it has the
// exact amount and is named in the text (RF or number), comes from the
// party's own account, or has the party's name and is due within a week,
// and no other suggestion is as strong. A suggestion of strength 1 is not
// clear when the text names another document.
func clearBest(ranked []Suggestion) int {
	if len(ranked) == 0 {
		return -1
	}
	best := ranked[0].strength()
	if best == 0 {
		return -1
	}
	for _, o := range ranked[1:] {
		if o.strength() >= best || (best == 1 && o.named()) {
			return -1
		}
	}
	return 0
}

// Points per reason, and the least a suggestion needs: an equal amount
// alone is too common to suggest anything.
const (
	pointsRF        = 60
	pointsNumber    = 40
	pointsAmount    = 30
	pointsIBAN      = 25
	pointsName      = 15
	pointsDateNear  = 5
	pointsDateMonth = 2
	pointsBatch     = 45
	minScore        = 35
)

// Suggest ranks the candidates t might pay, best first, at most limit.
// Money in is matched with sales invoices and suppliers' refunds, money
// out with incoming documents and refunds to customers.
func Suggest(t Transaction, cands []Candidate, limit int) []Suggestion {
	text := alnumUpper(t.Description + " " + t.BankReference)
	rfs := map[string]bool{}
	for _, rf := range FindRFs(t.Description + " " + t.BankReference) {
		rfs[rf] = true
	}
	in := t.AmountMinor > 0
	var out []Suggestion
	for _, c := range cands {
		if c.MoneyIn() != in || c.OpenMinor <= 0 {
			continue
		}
		if s := score(t, c, text, rfs); s.Score >= minScore {
			out = append(out, s)
		}
	}
	// A document named in the text with its exact amount goes before any
	// that only has more of the small reasons.
	sort.SliceStable(out, func(i, j int) bool {
		if si, sj := out[i].strength(), out[j].strength(); si != sj {
			return si > sj
		}
		return out[i].Score > out[j].Score
	})
	if i := clearBest(out); i >= 0 {
		out[i].Best = true
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// score is how well t fits c and why; text is t's description and bank
// reference (alnumUpper), rfs the RF references they hold.
func score(t Transaction, c Candidate, text string, rfs map[string]bool) Suggestion {
	s := Suggestion{Candidate: c}
	add := func(r Reason, p int) { s.Score += p; s.Reasons = append(s.Reasons, r) }
	if c.Batch != nil && abs(t.AmountMinor) == c.Batch.ItemAmount {
		add(ReasonBatch, pointsBatch)
	}
	if c.RF != "" && rfs[c.RF] {
		add(ReasonRF, pointsRF)
	}
	if mentions(text, c.Number) || mentions(text, c.Reference) {
		add(ReasonNumber, pointsNumber)
	}
	if abs(t.AmountMinor) == c.OpenMinor {
		add(ReasonAmount, pointsAmount)
	}
	if c.PartyIBAN != "" && bank.NormalizeIBAN(c.PartyIBAN) == bank.NormalizeIBAN(t.CounterpartyIBAN) {
		add(ReasonIBAN, pointsIBAN)
	}
	if SameParty(c.PartyName, t.CounterpartyName) {
		add(ReasonName, pointsName)
	}
	if days, ok := c.daysFrom(t.BookingDate); ok {
		switch {
		case days <= 7:
			add(ReasonDate, pointsDateNear)
			s.dateNear = true
		case days <= 31:
			add(ReasonDate, pointsDateMonth)
		}
	}
	return s
}

// daysFrom is how many days day is from the document's due date, or from
// its own date when that is nearer and known; ok is false without either.
func (c Candidate) daysFrom(day time.Time) (int64, bool) {
	if day.IsZero() {
		return 0, false
	}
	best, ok := int64(0), false
	for _, d := range []*time.Time{c.DueDate, c.Date} {
		if d == nil {
			continue
		}
		if n := abs(int64(day.Sub(*d).Hours() / 24)); !ok || n < best {
			best, ok = n, true
		}
	}
	return best, ok
}

// AutoMatch is the one sales invoice t pays beyond doubt: money in whose
// text holds the invoice's RF reference and whose amount is its open
// balance. Nothing else matches by itself.
func AutoMatch(t Transaction, cands []Candidate) *Candidate {
	if t.AmountMinor <= 0 {
		return nil
	}
	rfs := map[string]bool{}
	for _, rf := range FindRFs(t.Description + " " + t.BankReference) {
		rfs[rf] = true
	}
	if len(rfs) == 0 {
		return nil
	}
	var found *Candidate
	for i := range cands {
		c := cands[i]
		if c.Kind != TargetInvoice || c.Refund || c.RF == "" || !rfs[c.RF] || c.OpenMinor != t.AmountMinor {
			continue
		}
		if found != nil {
			return nil
		}
		found = &cands[i]
	}
	return found
}

func alnumUpper(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// mentions reports whether text (already alnumUpper) holds the number;
// short numbers say too little.
func mentions(text, number string) bool {
	n := alnumUpper(number)
	return utf8.RuneCountInString(n) >= 4 && strings.Contains(text, n)
}

var legalForms = map[string]bool{
	"bv": true, "nv": true, "vof": true, "gmbh": true, "ltd": true, "llc": true, "inc": true,
	"sarl": true, "lda": true, "ltda": true, "the": true, "and": true, "en": true,
}

func nameTokens(s string) map[string]bool {
	out := map[string]bool{}
	for _, f := range strings.FieldsFunc(strings.ToLower(strings.ReplaceAll(s, ".", "")), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if utf8.RuneCountInString(f) >= 3 && !legalForms[f] {
			out[f] = true
		}
	}
	return out
}

// SameParty reports whether two names likely name the same party: at
// least half the words of the shorter one appear in the other.
func SameParty(a, b string) bool {
	ta, tb := nameTokens(a), nameTokens(b)
	if len(ta) == 0 || len(tb) == 0 {
		return false
	}
	if len(ta) > len(tb) {
		ta, tb = tb, ta
	}
	shared := 0
	for w := range ta {
		if tb[w] {
			shared++
		}
	}
	return shared*2 >= len(ta)
}

// LinkedPayment is a payment of a sales invoice or incoming document
// made from a transaction. AmountMinor has the transaction's sign.
type LinkedPayment struct {
	Kind        Target
	PaymentID   string
	TargetID    string
	Label       string
	AmountMinor int64
	Via         Via
}

// CategoryUse is a ledger category earlier transactions of the same
// counterparty were booked on, and how often.
type CategoryUse struct {
	LedgerAccountID string
	Times           int
}

// PaidLink is how a document's payment came from the bank, for showing on
// the document.
type PaidLink struct {
	PaymentID     string
	TransactionID string
	AccountID     string
	AccountName   string
	BookingDate   time.Time
}

// ProviderOrder is an order paid through a payment provider: money the
// provider holds until it pays it out.
type ProviderOrder struct {
	OrderID    string
	Number     string
	PaidAt     time.Time
	TotalMinor int64
	Currency   string
}

// MatchRepository keeps what transactions are matched with, and the
// shop's rules. Every call runs in the caller's tenant transaction.
type MatchRepository interface {
	// LockTransaction reads a transaction and holds it until the
	// transaction ends, so two matches cannot both take its last euro.
	LockTransaction(ctx context.Context, id string) (*Transaction, error)
	// TransactionsByIDs reads transactions (with what is matched of them).
	TransactionsByIDs(ctx context.Context, ids []string) ([]Transaction, error)
	Allocations(ctx context.Context, transactionID string) ([]Allocation, error)
	AddAllocation(ctx context.Context, a *Allocation) error
	DeleteAllocation(ctx context.Context, transactionID, id string) error
	// Payments are the invoice and incoming document payments made from
	// the transaction.
	Payments(ctx context.Context, transactionID string) ([]LinkedPayment, error)
	// PaidLinks tells, per payment id, which transaction made it.
	PaidLinks(ctx context.Context, paymentIDs []string) ([]PaidLink, error)
	// PartyIBANs are the IBANs of the given customers or suppliers.
	CustomerIBANs(ctx context.Context, ids []string) (map[string]string, error)
	SupplierIBANs(ctx context.Context, ids []string) (map[string]string, error)
	// CategoriesUsed are the categories earlier transactions of this
	// counterparty (by IBAN, else by name) were booked on, most used first.
	CategoriesUsed(ctx context.Context, iban, name string, limit int) ([]CategoryUse, error)

	ListRules(ctx context.Context) ([]Rule, error)
	GetRule(ctx context.Context, id string) (*Rule, error)
	CreateRule(ctx context.Context, r *Rule) error
	UpdateRule(ctx context.Context, r *Rule) error
	DeleteRule(ctx context.Context, id string) error

	// ProviderOrders are the orders paid through a provider in
	// (from, to], oldest first.
	ProviderOrders(ctx context.Context, account Account, from *time.Time, to time.Time) ([]ProviderOrder, error)
	// LastPayoutBefore is the date of the latest transfer from the
	// provider account before the given transaction's date (not that
	// transaction itself); nil when there is none.
	LastPayoutBefore(ctx context.Context, providerAccountID, transactionID string, before time.Time) (*time.Time, error)
	// PaymentFeesAccount is the ledger account with the payment fees
	// role, "" when the chart has none.
	PaymentFeesAccount(ctx context.Context) (string, error)
	// PayoutFee is the fee transaction booked with a payout, nil when
	// there is none.
	PayoutFee(ctx context.Context, payoutID string) (*Transaction, error)
}
