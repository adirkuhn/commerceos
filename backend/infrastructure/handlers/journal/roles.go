package journal

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	genjournal "github.com/adirkuhn/commerceos/api/journal"
	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
)

// Roles is what the API needs of the ledger roles use case.
type Roles interface {
	List(ctx context.Context) ([]appbookkeeping.RoleStatus, error)
	Assign(ctx context.Context, r ledger.Role, accountID string) (appbookkeeping.RoleStatus, error)
}

// WithRoles adds the ledger roles routes' use case.
func (h *Handler) WithRoles(r Roles) *Handler {
	h.roles = r
	return h
}

func toRole(s appbookkeeping.RoleStatus) genjournal.LedgerRole {
	out := genjournal.LedgerRole{Role: string(s.Role), Group: genjournal.LedgerRoleGroup(s.Group), ProfitAndLoss: s.Role.ProfitAndLoss(),
		InUse: s.InUse, Rebooks: s.Rebooks}
	if s.Account != nil {
		out.Account = &genjournal.LedgerRoleAccount{Id: s.Account.ID, Code: s.Account.Code, Name: s.Account.Name}
	}
	return out
}

func (h *Handler) ListLedgerRoles(c *gin.Context) {
	list, err := h.roles.List(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]genjournal.LedgerRole, len(list))
	for i, s := range list {
		out[i] = toRole(s)
	}
	c.JSON(http.StatusOK, genjournal.LedgerRoleListResponse{Data: out})
}

func (h *Handler) AssignLedgerRole(c *gin.Context, role string) {
	var req genjournal.LedgerRoleInput
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	s, err := h.roles.Assign(c.Request.Context(), ledger.Role(role), req.AccountId)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genjournal.LedgerRoleResponse{Data: toRole(s)})
}
