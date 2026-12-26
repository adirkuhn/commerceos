package bank

import (
	"context"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"

	genbank "github.com/adirkuhn/commerceos/api/bank"
	appbanking "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/banking"
)

type matchService interface {
	GetMatches(ctx context.Context, transactionID string) (*appbanking.Matches, error)
	Suggest(ctx context.Context, transactionID string) (*appbanking.Suggestions, error)
	Link(ctx context.Context, transactionID string, in appbanking.LinkInput) (*appbanking.Matches, error)
	SearchPayments(ctx context.Context, in appbanking.PaymentSearchInput) (*appbanking.PaymentSearch, error)
	Unlink(ctx context.Context, transactionID string, in appbanking.UnlinkInput) (*appbanking.Matches, error)
	GetPayout(ctx context.Context, transactionID, providerAccountID string) (*appbanking.Payout, error)
	BookPayout(ctx context.Context, transactionID string, in appbanking.PayoutInput) (*appbanking.PayoutResult, error)
	PaidLinks(ctx context.Context, paymentIDs []string) ([]banking.PaidLink, error)
	ListRules(ctx context.Context) ([]banking.Rule, error)
	CreateRule(ctx context.Context, in banking.RuleInput) (*banking.Rule, error)
	UpdateRule(ctx context.Context, id string, in banking.RuleInput) (*banking.Rule, error)
	DeleteRule(ctx context.Context, id string) error
}

// maxPaidLinks bounds one paid-links question.
const maxPaidLinks = 200

func (h *Handler) matches(c *gin.Context, m *appbanking.Matches, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	out, err := h.matchesDTO(c.Request.Context(), m)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genbank.BankMatchesResponse{Data: out})
}

func (h *Handler) matchesDTO(ctx context.Context, m *appbanking.Matches) (genbank.BankMatches, error) {
	cur, err := h.currencies(ctx)
	if err != nil {
		return genbank.BankMatches{}, err
	}
	out := genbank.BankMatches{Transaction: toTransaction(m.Transaction, cur[m.Transaction.AccountID]),
		Payments: make([]genbank.BankLinkedPayment, len(m.Payments)), Allocations: make([]genbank.BankAllocation, len(m.Allocations)),
		BookedOn: date(m.BookedOn)}
	for i, p := range m.Payments {
		out.Payments[i] = genbank.BankLinkedPayment{Kind: genbank.BankLinkedPaymentKind(p.Kind), PaymentId: p.PaymentID,
			TargetId: p.TargetID, Label: p.Label, AmountMinor: p.AmountMinor, Via: genbank.LinkVia(p.Via)}
	}
	for i, a := range m.Allocations {
		out.Allocations[i] = genbank.BankAllocation{Id: a.ID, AmountMinor: a.AmountMinor, LedgerAccountId: a.LedgerAccountID,
			CounterAccountId: a.CounterAccountID, Note: a.Note, Via: genbank.LinkVia(a.Via), RuleId: a.RuleID, CreatedAt: a.CreatedAt}
	}
	return out, nil
}

func (h *Handler) GetBankMatches(c *gin.Context, id string) {
	m, err := h.match.GetMatches(c.Request.Context(), id)
	h.matches(c, m, err)
}

func (h *Handler) LinkBankTransaction(c *gin.Context, id string) {
	var body genbank.BankLinkInput
	if !bind(c, &body) {
		return
	}
	in := appbanking.LinkInput{InvoiceID: deref(body.InvoiceId), IncomingID: deref(body.IncomingDocumentId),
		LedgerAccountID: body.LedgerAccountId, CounterAccountID: body.CounterAccountId, Note: deref(body.Note), PaymentID: deref(body.PaymentId)}
	if body.AmountMinor != nil {
		in.AmountMinor = *body.AmountMinor
	}
	m, err := h.match.Link(c.Request.Context(), id, in)
	h.matches(c, m, err)
}

func (h *Handler) UnlinkBankPayment(c *gin.Context, id, paymentID string) {
	m, err := h.match.Unlink(c.Request.Context(), id, appbanking.UnlinkInput{PaymentID: paymentID})
	h.matches(c, m, err)
}

func (h *Handler) UnlinkBankAllocation(c *gin.Context, id, allocationID string) {
	m, err := h.match.Unlink(c.Request.Context(), id, appbanking.UnlinkInput{AllocationID: allocationID})
	h.matches(c, m, err)
}

func (h *Handler) SuggestBankMatches(c *gin.Context, id string) {
	s, err := h.match.Suggest(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	out := genbank.BankSuggestions{Documents: make([]genbank.BankSuggestion, len(s.Documents)),
		Categories: make([]genbank.BankCategoryUse, len(s.Categories)), Providers: []genbank.BankAccount{}}
	for i, d := range s.Documents {
		out.Documents[i] = genbank.BankSuggestion{Kind: genbank.BankSuggestionKind(d.Kind), Id: d.ID, Number: d.Number,
			Reference: d.Reference, OpenMinor: d.OpenMinor, Currency: d.Currency, DueDate: date(d.DueDate),
			PartyName: d.PartyName, Score: d.Score, Best: d.Best, Reasons: reasons(d.Reasons), Refund: d.Refund}
		if d.Batch != nil {
			out.Documents[i].BatchId = &d.Batch.BatchID
		}
	}
	out.Batches = make([]genbank.PaymentBatch, len(s.Batches))
	for i, b := range s.Batches {
		out.Batches[i] = toBatch(b)
	}
	for i, u := range s.Categories {
		out.Categories[i] = genbank.BankCategoryUse{LedgerAccountId: u.LedgerAccountID, Times: u.Times}
	}
	if s.Rule != nil {
		r := toRule(*s.Rule)
		out.Rule = &r
	}
	for _, a := range s.Providers {
		out.Providers = append(out.Providers, toAccount(banking.Summary{Account: a}))
	}
	c.JSON(http.StatusOK, genbank.BankSuggestionsResponse{Data: out})
}

func (h *Handler) GetBankPayout(c *gin.Context, id string, p genbank.GetBankPayoutParams) {
	po, err := h.match.GetPayout(c.Request.Context(), id, p.AccountId)
	if err != nil {
		fail(c, err)
		return
	}
	out := genbank.BankPayout{From: date(po.From), To: openapi_types.Date{Time: po.To}, GrossMinor: po.GrossMinor,
		FeeMinor: po.FeeMinor, FeeDetail: genbank.BankFeeDetail(po.Detail), Orders: make([]genbank.BankProviderOrder, len(po.Orders))}
	for i, o := range po.Orders {
		out.Orders[i] = genbank.BankProviderOrder{OrderId: o.OrderID, Number: o.Number, PaidAt: o.PaidAt, TotalMinor: o.TotalMinor, Currency: o.Currency}
	}
	c.JSON(http.StatusOK, genbank.BankPayoutResponse{Data: out})
}

func (h *Handler) BookBankPayout(c *gin.Context, id string) {
	var body genbank.BankPayoutBookingInput
	if !bind(c, &body) {
		return
	}
	r, err := h.match.BookPayout(c.Request.Context(), id, appbanking.PayoutInput{ProviderAccountID: body.ProviderAccountId, FeeMinor: body.FeeMinor})
	if err != nil {
		fail(c, err)
		return
	}
	m, err := h.matchesDTO(c.Request.Context(), r.Matches)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genbank.BankPayoutBookingResponse{Data: genbank.BankPayoutBooking{Matches: m, Split: genbank.BankPayoutSplit{
		GrossMinor: r.Split.GrossMinor, FeeMinor: r.Split.FeeMinor, NetMinor: r.Split.NetMinor, FeeDetail: genbank.BankFeeDetail(r.Split.Detail)}}})
}

func (h *Handler) ListBankPaidLinks(c *gin.Context, p genbank.ListBankPaidLinksParams) {
	var ids []string
	for _, id := range strings.Split(p.PaymentIds, ",") {
		if id = strings.TrimSpace(id); id != "" && len(ids) < maxPaidLinks {
			ids = append(ids, id)
		}
	}
	list, err := h.match.PaidLinks(c.Request.Context(), ids)
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]genbank.BankPaidLink, len(list))
	for i, l := range list {
		out[i] = genbank.BankPaidLink{PaymentId: l.PaymentID, TransactionId: l.TransactionID, AccountId: l.AccountID,
			AccountName: l.AccountName, BookingDate: openapi_types.Date{Time: l.BookingDate}}
	}
	c.JSON(http.StatusOK, genbank.BankPaidLinkListResponse{Data: out})
}

func toRule(r banking.Rule) genbank.BankRule {
	return genbank.BankRule{Id: r.ID, Name: r.Name, Position: r.Position, Active: r.Active, Direction: genbank.BankRuleDirection(r.Direction),
		CounterpartyContains: r.CounterpartyContains, CounterpartyIban: r.CounterpartyIBAN, DescriptionContains: r.DescriptionContains,
		MinAmountMinor: r.MinAmountMinor, MaxAmountMinor: r.MaxAmountMinor, LedgerAccountId: r.LedgerAccountID,
		CounterAccountId: r.CounterAccountID, Auto: r.Auto}
}

func ruleInput(b genbank.BankRuleInput) banking.RuleInput {
	in := banking.RuleInput{Name: b.Name, Active: b.Active, Auto: b.Auto, CounterpartyContains: deref(b.CounterpartyContains),
		CounterpartyIBAN: deref(b.CounterpartyIban), DescriptionContains: deref(b.DescriptionContains),
		MinAmountMinor: b.MinAmountMinor, MaxAmountMinor: b.MaxAmountMinor, LedgerAccountID: b.LedgerAccountId, CounterAccountID: b.CounterAccountId}
	if b.Position != nil {
		in.Position = *b.Position
	}
	if b.Direction != nil {
		in.Direction = string(*b.Direction)
	}
	return in
}

func (h *Handler) ListBankRules(c *gin.Context) {
	list, err := h.match.ListRules(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]genbank.BankRule, len(list))
	for i, r := range list {
		out[i] = toRule(r)
	}
	c.JSON(http.StatusOK, genbank.BankRuleListResponse{Data: out})
}

func (h *Handler) rule(c *gin.Context, status int, r *banking.Rule, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(status, genbank.BankRuleResponse{Data: toRule(*r)})
}

func (h *Handler) CreateBankRule(c *gin.Context) {
	var body genbank.BankRuleInput
	if !bind(c, &body) {
		return
	}
	r, err := h.match.CreateRule(c.Request.Context(), ruleInput(body))
	h.rule(c, http.StatusCreated, r, err)
}

func (h *Handler) UpdateBankRule(c *gin.Context, id string) {
	var body genbank.BankRuleInput
	if !bind(c, &body) {
		return
	}
	r, err := h.match.UpdateRule(c.Request.Context(), id, ruleInput(body))
	h.rule(c, http.StatusOK, r, err)
}

func (h *Handler) DeleteBankRule(c *gin.Context, id string) {
	if err := h.match.DeleteRule(c.Request.Context(), id); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
