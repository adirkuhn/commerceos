//go:build integration

package repositories_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// Setting many customers' language returns only those that changed, with
// what they had; another shop's customer is never touched. An order's
// language fills in an empty one, never one set by hand.
func TestCustomerRepo_Integration_Languages(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	_, otherCtx := newTestTenant()
	repo := repositories.NewCustomerRepo(db)

	create := func(ctx context.Context, cs ...*customersDomain.Customer) {
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			for _, c := range cs {
				c.TenantID, c.DateCreated, c.DateModified = tenant.IDFromContext(ctx), time.Now(), time.Now()
				if err := repo.Create(ctx, c); err != nil {
					return err
				}
			}
			return nil
		}))
	}
	none := &customersDomain.Customer{FirstName: "Ana"}
	english := &customersDomain.Customer{FirstName: "Bea", Invoicing: customersDomain.Invoicing{Language: "en"}}
	dutch := &customersDomain.Customer{FirstName: "Cas", Invoicing: customersDomain.Invoicing{Language: "nl"}}
	create(ctx, none, english, dutch)
	other := &customersDomain.Customer{FirstName: "Dirk"}
	create(otherCtx, other)

	var changes []customersDomain.LanguageChange
	var filledEnglish, filledNone bool
	require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
		var err error
		if changes, err = repo.SetLanguages(ctx, []string{none.ID, english.ID, dutch.ID, other.ID}, "nl"); err != nil {
			return err
		}
		if _, filledEnglish, err = repo.FollowOrderLanguage(ctx, english.ID, "pt-BR"); err != nil {
			return err
		}
		if _, err = repo.SetLanguages(ctx, []string{none.ID}, ""); err != nil {
			return err
		}
		_, filledNone, err = repo.FollowOrderLanguage(ctx, none.ID, "pt-BR")
		return err
	}))

	assert.ElementsMatch(t, []customersDomain.LanguageChange{{ID: none.ID, Before: ""}, {ID: english.ID, Before: "en"}}, changes)
	assert.False(t, filledEnglish, "a language set is never replaced")
	assert.True(t, filledNone)
	language := func(ctx context.Context, id string) string {
		var c *customersDomain.Customer
		require.NoError(t, tenant.WithTenant(ctx, db, func(ctx context.Context) error {
			var err error
			c, err = repo.FindByID(ctx, id)
			return err
		}))
		return c.Invoicing.Language
	}
	assert.Equal(t, "pt-BR", language(ctx, none.ID))
	assert.Equal(t, "nl", language(ctx, english.ID))
	assert.Equal(t, "", language(otherCtx, other.ID), "another shop's customer is not touched")
}
