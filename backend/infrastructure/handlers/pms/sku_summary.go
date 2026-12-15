package pms

import (
	"net/http"

	"github.com/gin-gonic/gin"

	genpms "github.com/adirkuhn/commerceos/api/pms"
)

// GetSKUSummary answers GET /pms/skus/{id}: a SKU's code, product, variant
// and selling price, for hover cards and the /skus/{id} short link.
func (h *Handler) GetSKUSummary(c *gin.Context, id genpms.Id) {
	s, err := h.getSKUSummary.Execute(c.Request.Context(), id)
	if err := mapError(c, err); err != nil {
		return
	}
	c.JSON(http.StatusOK, genpms.SKUSummaryResponse{Data: &genpms.SKUSummary{
		Id: s.ID, SkuCode: s.SKUCode, ProductId: s.ProductID, ProductName: s.ProductName,
		VariantId: s.VariantID, VariantName: s.VariantName, UnitType: genpms.SKUUnitType(s.UnitType),
		PriceMinorUnits: s.PriceMinorUnits, SalePriceMinorUnits: s.SalePriceMinorUnits, CurrencyCode: s.CurrencyCode,
	}})
}
