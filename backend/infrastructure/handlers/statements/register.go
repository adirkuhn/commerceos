package statements

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"gorm.io/gorm"

	genstatements "github.com/adirkuhn/commerceos/api/statements"
	appassets "github.com/adirkuhn/commerceos/application/assets"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/assets"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// AssetRegister is application/assets.
type AssetRegister interface {
	Register(ctx context.Context, from, to time.Time) (assets.Register, error)
}

// WithAssets adds the fixed asset register to h.
func (h *Handler) WithAssets(a AssetRegister) *Handler {
	h.assets = a
	return h
}

// NewAssetService wires application/assets to its repositories.
func NewAssetService(db *gorm.DB, outbox eventrecord.Enqueuer) *appassets.Service {
	return appassets.NewService(appassets.Deps{DB: db, Store: repositories.NewFixedAssetRepo(db), Chart: repositories.NewLedgerRepo(db),
		Roles: repositories.NewStockBooksRepo(db), Setups: repositories.NewLedgerSetupRepo(db), Settings: repositories.NewTenantSettingsRepo(db),
		Documents: repositories.NewIncomingDocumentRepo(db), Outbox: outbox})
}

var registerTexts = map[string]map[string]string{
	"en": {"assetRegister": "Fixed asset register", "reg.costStart": "Cost at start", "reg.additions": "Bought",
		"reg.accStart": "Written off before", "reg.depreciation": "Depreciation", "reg.disposed": "Disposed (book value)",
		"reg.costEnd": "Cost at end", "reg.accEnd": "Written off at end", "reg.bookValue": "Book value"},
	"nl": {"assetRegister": "Activastaat", "reg.costStart": "Aanschafwaarde begin", "reg.additions": "Investeringen",
		"reg.accStart": "Afgeschreven begin", "reg.depreciation": "Afschrijving", "reg.disposed": "Desinvesteringen (boekwaarde)",
		"reg.costEnd": "Aanschafwaarde eind", "reg.accEnd": "Afgeschreven eind", "reg.bookValue": "Boekwaarde"},
	"pt-BR": {"assetRegister": "Registro do ativo imobilizado", "reg.costStart": "Custo inicial", "reg.additions": "Aquisições",
		"reg.accStart": "Depreciação anterior", "reg.depreciation": "Depreciação", "reg.disposed": "Baixas (valor contábil)",
		"reg.costEnd": "Custo final", "reg.accEnd": "Depreciação acumulada final", "reg.bookValue": "Valor contábil"},
}

func init() {
	for lang, m := range registerTexts {
		for k, v := range m {
			texts[lang][k] = v
		}
	}
}

func registerAmounts(r assets.RegisterRow) genstatements.FixedAssetRegisterAmounts {
	return genstatements.FixedAssetRegisterAmounts{CostStart: r.CostStart, Additions: r.Additions, AccumulatedStart: r.AccumulatedStart,
		Depreciation: r.Depreciation, DisposedCost: r.DisposedCost, DisposedAccumulated: r.DisposedAccumulated,
		CostEnd: r.CostEnd, AccumulatedEnd: r.AccumulatedEnd, BookValueEnd: r.BookValueEnd}
}

func toRegister(reg assets.Register) genstatements.FixedAssetRegister {
	out := genstatements.FixedAssetRegister{From: date(reg.From), To: date(reg.To), Rows: []genstatements.FixedAssetRegisterRow{},
		Totals: registerAmounts(reg.Totals)}
	for _, r := range reg.Rows {
		a := registerAmounts(r)
		row := genstatements.FixedAssetRegisterRow{AssetId: uuidFrom(r.Asset.ID), Name: r.Asset.Name, PurchaseDate: date(r.Asset.PurchaseDate),
			CostStart: a.CostStart, Additions: a.Additions, AccumulatedStart: a.AccumulatedStart, Depreciation: a.Depreciation,
			DisposedCost: a.DisposedCost, DisposedAccumulated: a.DisposedAccumulated, CostEnd: a.CostEnd,
			AccumulatedEnd: a.AccumulatedEnd, BookValueEnd: a.BookValueEnd}
		if r.Asset.DisposedOn != nil {
			d := openapi_types.Date{Time: *r.Asset.DisposedOn}
			row.DisposedOn = &d
		}
		out.Rows = append(out.Rows, row)
	}
	return out
}

func (h *Handler) GetFixedAssetRegister(c *gin.Context, params genstatements.GetFixedAssetRegisterParams) {
	reg, err := h.assets.Register(c.Request.Context(), params.From.Time, params.To.Time)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genstatements.FixedAssetRegisterResponse{Data: toRegister(reg)})
}

func (h *Handler) ExportFixedAssetRegister(c *gin.Context, params genstatements.ExportFixedAssetRegisterParams) {
	reg, err := h.assets.Register(c.Request.Context(), params.From.Time, params.To.Time)
	if err != nil {
		fail(c, err)
		return
	}
	file(c, "fixed-asset-register-"+params.From.Format("2006-01-02")+"-"+params.To.Format("2006-01-02"), str(params.Format),
		registerReport(reg, lang(str(params.Lang))))
}

// registerReport has a line per asset with its movements, then the
// totals. Disposals show the book value that left.
func registerReport(reg assets.Register, lang string) report {
	l := labelsFor(lang)
	r := report{title: l["assetRegister"], subtitle: l["period"] + " " + dayText(reg.From) + " - " + dayText(reg.To), lang: lang,
		columns: []string{l["reg.costStart"], l["reg.additions"], l["reg.accStart"], l["reg.depreciation"], l["reg.disposed"],
			l["reg.costEnd"], l["reg.accEnd"], l["reg.bookValue"]}}
	amounts := func(x assets.RegisterRow) []int64 {
		return []int64{x.CostStart, x.Additions, x.AccumulatedStart, x.Depreciation, x.DisposedCost - x.DisposedAccumulated,
			x.CostEnd, x.AccumulatedEnd, x.BookValueEnd}
	}
	for _, x := range reg.Rows {
		r.lines = append(r.lines, line{code: dayText(x.Asset.PurchaseDate), label: x.Asset.Name, amounts: amounts(x)})
	}
	r.lines = append(r.lines, line{label: l["total"], amounts: amounts(reg.Totals), kind: "grand"})
	return r
}
