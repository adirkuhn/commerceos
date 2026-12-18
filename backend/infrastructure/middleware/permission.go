package middleware

import (
	"context"

	"gorm.io/gorm"

	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// GroupPermissions is the PermissionChecker RoleGuard uses: a rule is held
// when one of the user's groups in their own tenant has it.
type GroupPermissions struct {
	db   *gorm.DB
	repo *repositories.GroupPermissionRepo
}

func NewGroupPermissions(db *gorm.DB) *GroupPermissions {
	return &GroupPermissions{db: db, repo: repositories.NewGroupPermissionRepo(db)}
}

func (p *GroupPermissions) HasPermission(ctx context.Context, userID string, rule iamDomain.Rule) (bool, error) {
	var allowed bool
	err := tenant.WithTenant(ctx, p.db, func(ctx context.Context) error {
		var e error
		allowed, e = p.repo.HasPermission(ctx, userID, rule)
		return e
	})
	return allowed, err
}
