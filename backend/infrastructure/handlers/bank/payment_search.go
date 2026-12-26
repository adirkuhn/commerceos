package bank

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"

	genbank "github.com/adirkuhn/commerceos/api/bank"
	appbanking "github.com/adirkuhn/commerceos/application/banking"
)

func dayOf(d *openapi_types.Date) *time.Time {
	if d == nil {
		return nil
	}
	t := d.Time
	return &t
}

func (h *Handler) SearchBankPayments(c *gin.Context, p genbank.SearchBankPaymentsParams) {
	in := appbanking.PaymentSearchInput{InvoiceID: deref(p.InvoiceId), IncomingID: deref(p.IncomingDocumentId), Text: deref(p.Q),
		From: dayOf(p.From), To: dayOf(p.To), AmountMin: p.AmountMin, AmountMax: p.AmountMax, Page: 1, PerPage: 20}
	if p.Page != nil {
		in.Page = *p.Page
	}
	if p.PerPage != nil {
		in.PerPage = *p.PerPage
	}
	s, err := h.match.SearchPayments(c.Request.Context(), in)
	if err != nil {
		fail(c, err)
		return
	}
	cur := s.Target.Currency
	out := genbank.BankPaymentSearch{
		Target: genbank.BankPaymentTarget{Kind: genbank.BankPaymentTargetKind(s.Target.Kind), Id: s.Target.ID, Label: s.Target.Label,
			Currency: cur, OpenMinor: s.Target.OpenMinor, MoneyIn: s.Target.MoneyIn, WaitingPayments: []genbank.BankWaitingPayment{}},
		Suggestions: make([]genbank.BankTransactionSuggestion, len(s.Suggestions)),
		Results:     make([]genbank.BankFoundTransaction, len(s.Results)),
	}
	for _, w := range s.Target.Waiting {
		out.Target.WaitingPayments = append(out.Target.WaitingPayments, genbank.BankWaitingPayment{Id: w.ID,
			PaidOn: openapi_types.Date{Time: w.PaidOn}, AmountMinor: w.AmountMinor})
	}
	for i, x := range s.Suggestions {
		out.Suggestions[i] = genbank.BankTransactionSuggestion{Transaction: toTransaction(x.Transaction, cur), AccountName: x.AccountName,
			BookedOn: date(x.BookedOn), Score: x.Score, Best: x.Best, Reasons: reasons(x.Reasons)}
	}
	for i, x := range s.Results {
		out.Results[i] = genbank.BankFoundTransaction{Transaction: toTransaction(x.Transaction, cur), AccountName: x.AccountName,
			BookedOn: date(x.BookedOn)}
	}
	var resp genbank.BankPaymentSearchResponse
	resp.Data = out
	resp.Meta.Total, resp.Meta.Page, resp.Meta.PerPage = s.Total, in.Page, in.PerPage
	c.JSON(http.StatusOK, resp)
}
