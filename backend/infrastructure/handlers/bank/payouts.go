package bank

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"

	genbank "github.com/adirkuhn/commerceos/api/bank"
	appbanking "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/domain/banking"
)

// payoutService reads payment providers' payout reports.
type payoutService interface {
	ImportPayouts(ctx context.Context, accountID string, file appbanking.Upload) (*appbanking.PayoutImport, error)
	ListProviderPayouts(ctx context.Context, accountID string, page, perPage int) ([]banking.PayoutSummary, int, error)
	GetProviderPayout(ctx context.Context, id string) (*banking.ProviderPayout, error)
}

// payoutsPerPage is a page of payouts when the request names none.
const payoutsPerPage = 50

func (h *Handler) ImportProviderPayouts(c *gin.Context, id string) {
	u, ok := readUpload(c)
	if !ok {
		return
	}
	res, err := h.payout.ImportPayouts(c.Request.Context(), id, u)
	if err != nil {
		fail(c, err)
		return
	}
	imp := res.Import
	out := genbank.PayoutImport{Added: res.Added, Known: res.Known, Payouts: make([]genbank.ProviderPayout, len(res.Payouts)),
		Import: genbank.BankImport{Id: imp.ID, AccountId: imp.AccountID, Format: genbank.ImportFormat(imp.Format),
			FileName: imp.FileName, Added: imp.Added, Skipped: imp.Skipped, Adopted: imp.Adopted, CreatedAt: imp.CreatedAt}}
	for i, p := range res.Payouts {
		out.Payouts[i] = toPayout(p.ProviderPayout, p.Totals)
	}
	if b := res.Booking; b != nil {
		out.Booking = &genbank.PayoutBooking{FeesBooked: b.FeesBooked, RowsMatched: b.RowsMatched, RowsAdopted: b.RowsAdopted,
			LinesLinked: b.LinesLinked, Unlinked: b.Unlinked, RowsAdded: b.RowsAdded, Locked: append([]string{}, b.Locked...)}
	}
	out.Skipped = make([]genbank.SkippedPayout, len(res.Skipped))
	for i, sp := range res.Skipped {
		out.Skipped[i] = genbank.SkippedPayout{ExternalId: sp.ExternalID, Currency: sp.Currency, Reason: genbank.SkippedPayoutReason(sp.Reason)}
	}
	c.JSON(http.StatusCreated, genbank.PayoutImportResponse{Data: out})
}

func (h *Handler) ListProviderPayouts(c *gin.Context, id string, p genbank.ListProviderPayoutsParams) {
	page, perPage := 1, payoutsPerPage
	if p.Page != nil {
		page = *p.Page
	}
	if p.PerPage != nil {
		perPage = *p.PerPage
	}
	list, total, err := h.payout.ListProviderPayouts(c.Request.Context(), id, page, perPage)
	if err != nil {
		fail(c, err)
		return
	}
	out := genbank.ProviderPayoutListResponse{Data: make([]genbank.ProviderPayout, len(list))}
	for i, s := range list {
		out.Data[i] = toPayout(s.ProviderPayout, s.Totals)
	}
	out.Meta.Total, out.Meta.Page, out.Meta.PerPage = total, page, perPage
	c.JSON(http.StatusOK, out)
}

func (h *Handler) GetProviderPayout(c *gin.Context, id string) {
	p, err := h.payout.GetProviderPayout(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	base := toPayout(*p, p.Totals())
	out := genbank.ProviderPayoutDetail{Id: base.Id, AccountId: base.AccountId, ImportId: base.ImportId, ExternalId: base.ExternalId,
		PaidOn: base.PaidOn, BankTransactionId: base.BankTransactionId, FeeTransactionId: base.FeeTransactionId, Totals: base.Totals,
		CreatedAt: base.CreatedAt, Lines: make([]genbank.PayoutLine, len(p.Lines))}
	for i, l := range p.Lines {
		out.Lines[i] = genbank.PayoutLine{Id: l.ID, ExternalId: l.ExternalID, Kind: genbank.PayoutKind(l.Kind),
			OccurredOn: openapi_types.Date{Time: l.OccurredOn}, GrossMinor: l.GrossMinor, FeeMinor: l.FeeMinor, NetMinor: l.NetMinor(),
			PaymentRef: l.PaymentRef, ChargeRef: l.ChargeRef, Description: l.Description, InvoicePaymentId: l.InvoicePaymentID,
			InvoiceNumber: l.InvoiceNumber, TransactionId: l.TransactionID}
		if l.InvoiceID != "" {
			inv := l.InvoiceID
			out.Lines[i].InvoiceId = &inv
		}
	}
	c.JSON(http.StatusOK, genbank.ProviderPayoutResponse{Data: out})
}

func toPayout(p banking.ProviderPayout, t banking.PayoutTotals) genbank.ProviderPayout {
	return genbank.ProviderPayout{Id: p.ID, AccountId: p.AccountID, ImportId: p.ImportID, ExternalId: p.ExternalID,
		PaidOn: openapi_types.Date{Time: p.PaidOn}, BankTransactionId: p.BankTransactionID, FeeTransactionId: p.FeeTransactionID,
		CreatedAt: p.CreatedAt, Totals: genbank.PayoutTotals{ChargesMinor: t.ChargesMinor, RefundsMinor: t.RefundsMinor,
			DisputesMinor: t.DisputesMinor, OtherMinor: t.OtherMinor, FeesMinor: t.FeesMinor, NetMinor: t.NetMinor, Lines: t.Lines}}
}
