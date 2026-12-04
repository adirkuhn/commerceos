package statements

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	genstatements "github.com/adirkuhn/commerceos/api/statements"
	"github.com/adirkuhn/commerceos/domain/statements"
)

// FinancialService is the part of application/statements behind the cash
// flow, revenue and costs over time, party and VAT-by-code reports.
type FinancialService interface {
	CashFlow(ctx context.Context, r statements.Range) (statements.CashFlow, error)
	Trend(ctx context.Context, r statements.Range, g statements.Grain, compare bool) (statements.Trend, error)
	Parties(ctx context.Context, side statements.PartySide, r statements.Range) (statements.PartyReport, error)
	VATByCode(ctx context.Context, r statements.Range) (statements.VATByCode, error)
}

func toRange(r statements.Range) genstatements.Range {
	return genstatements.Range{From: date(r.From), To: date(r.To)}
}

func toRanges(in []statements.Range) []genstatements.Range {
	out := make([]genstatements.Range, len(in))
	for i, r := range in {
		out[i] = toRange(r)
	}
	return out
}

func toCashAccount(a statements.CashAccount) genstatements.CashAccount {
	lines := make([]genstatements.CashFlowLine, len(a.Lines))
	for i, l := range a.Lines {
		lines[i] = genstatements.CashFlowLine{Category: genstatements.CashCategory(l.Category), In: l.In, Out: l.Out}
	}
	return genstatements.CashAccount{AccountId: a.AccountID, Code: a.Code, Name: a.Name, Opening: a.Opening, Closing: a.Closing,
		In: a.In, Out: a.Out, Lines: lines}
}

func toCashFlow(cf statements.CashFlow) genstatements.CashFlow {
	accs := make([]genstatements.CashAccount, len(cf.Accounts))
	for i, a := range cf.Accounts {
		accs[i] = toCashAccount(a)
	}
	return genstatements.CashFlow{Range: toRange(cf.Range), Accounts: accs, Total: toCashAccount(cf.Total)}
}

func toRevenueAndCosts(t statements.Trend) genstatements.RevenueAndCosts {
	return genstatements.RevenueAndCosts{Grain: genstatements.Grain(t.Grain), Buckets: toRanges(t.Buckets), Compare: toRanges(t.Compare),
		Sections: toSections(t.Sections), GrossMargin: amounts(t.GrossMargin), Result: amounts(t.Result)}
}

func toPartyTotals(p statements.PartyReport) genstatements.PartyTotals {
	parties := make([]genstatements.PartyTotal, len(p.Parties))
	for i, pt := range p.Parties {
		docs := make([]genstatements.PartyDocument, len(pt.Documents))
		for j, d := range pt.Documents {
			docs[j] = genstatements.PartyDocument{Type: d.Type, Id: d.ID, Date: date(d.Date), Amount: d.Amount}
		}
		parties[i] = genstatements.PartyTotal{PartyId: pt.PartyID, Name: pt.Name, Amount: pt.Amount, Documents: docs}
	}
	return genstatements.PartyTotals{Side: genstatements.PartySide(p.Side), Range: toRange(p.Range), Parties: parties, Total: p.Total}
}

func toVATByCode(v statements.VATByCode) genstatements.VatByCode {
	rows := make([]genstatements.VatCodeRow, len(v.Rows))
	for i, r := range v.Rows {
		boxes := r.Code.Boxes
		if boxes == nil {
			boxes = []string{}
		}
		rows[i] = genstatements.VatCodeRow{CodeId: uuid(r.Code.ID), Name: r.Code.Name, Kind: genstatements.VatCodeRowKind(r.Code.Kind),
			RateBasisPoints: r.Code.RateBasisPoints, Country: r.Code.Country, Boxes: boxes, Base: r.Base, Owed: r.Owed, Reclaim: r.Reclaim}
	}
	return genstatements.VatByCode{Range: toRange(v.Range), Rows: rows, Owed: v.Owed, Reclaim: v.Reclaim}
}

func period(from, to genstatements.From) statements.Range {
	return statements.Range{From: from.Time, To: to.Time}
}

func compareOn(b *bool) bool { return b != nil && *b }

func (h *Handler) GetCashFlow(c *gin.Context, params genstatements.GetCashFlowParams) {
	cf, err := h.fin.CashFlow(c.Request.Context(), period(params.From, params.To))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genstatements.CashFlowResponse{Data: toCashFlow(cf)})
}

func (h *Handler) ExportCashFlow(c *gin.Context, params genstatements.ExportCashFlowParams) {
	cf, err := h.fin.CashFlow(c.Request.Context(), period(params.From, params.To))
	if err != nil {
		fail(c, err)
		return
	}
	file(c, "cash-flow-"+params.From.Format("2006-01-02")+"-"+params.To.Format("2006-01-02"), str(params.Format),
		cashFlowReport(cf, lang(str(params.Lang))))
}

func (h *Handler) GetRevenueAndCosts(c *gin.Context, params genstatements.GetRevenueAndCostsParams) {
	t, err := h.fin.Trend(c.Request.Context(), period(params.From, params.To), statements.Grain(params.Grain), compareOn(params.Compare))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genstatements.RevenueAndCostsResponse{Data: toRevenueAndCosts(t)})
}

func (h *Handler) ExportRevenueAndCosts(c *gin.Context, params genstatements.ExportRevenueAndCostsParams) {
	t, err := h.fin.Trend(c.Request.Context(), period(params.From, params.To), statements.Grain(params.Grain), compareOn(params.Compare))
	if err != nil {
		fail(c, err)
		return
	}
	file(c, "revenue-and-costs-"+params.From.Format("2006-01-02")+"-"+params.To.Format("2006-01-02"), str(params.Format),
		trendReport(t, lang(str(params.Lang))))
}

func (h *Handler) GetPartyTotals(c *gin.Context, params genstatements.GetPartyTotalsParams) {
	p, err := h.fin.Parties(c.Request.Context(), statements.PartySide(params.Side), period(params.From, params.To))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genstatements.PartyTotalsResponse{Data: toPartyTotals(p)})
}

func (h *Handler) ExportPartyTotals(c *gin.Context, params genstatements.ExportPartyTotalsParams) {
	p, err := h.fin.Parties(c.Request.Context(), statements.PartySide(params.Side), period(params.From, params.To))
	if err != nil {
		fail(c, err)
		return
	}
	file(c, string(params.Side)+"-"+params.From.Format("2006-01-02")+"-"+params.To.Format("2006-01-02"), str(params.Format),
		partyReport(p, lang(str(params.Lang))))
}

func (h *Handler) GetVatByCode(c *gin.Context, params genstatements.GetVatByCodeParams) {
	v, err := h.fin.VATByCode(c.Request.Context(), period(params.From, params.To))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genstatements.VatByCodeResponse{Data: toVATByCode(v)})
}

func (h *Handler) ExportVatByCode(c *gin.Context, params genstatements.ExportVatByCodeParams) {
	v, err := h.fin.VATByCode(c.Request.Context(), period(params.From, params.To))
	if err != nil {
		fail(c, err)
		return
	}
	file(c, "vat-by-code-"+params.From.Format("2006-01-02")+"-"+params.To.Format("2006-01-02"), str(params.Format),
		vatByCodeReport(v, lang(str(params.Lang))))
}
