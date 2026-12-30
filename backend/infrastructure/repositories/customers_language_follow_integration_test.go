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

// #386: a customer's language follows the language of their orders (what
// they chose in the shop) until staff set one by hand: through the
// language action, or by changing it on the customer. A language a
// customer already had counts as set by hand.
func TestCustomerRepo_Integration_LanguageFollowsOrdersUntilStaffSetIt(t *testing.T) {
	t.Parallel()
	db := newIntegrationDB(t)
	_, ctx := newTestTenant()
	repo := repositories.NewCustomerRepo(db)
	in := func(fn func(ctx context.Context) error) { require.NoError(t, tenant.WithTenant(ctx, db, fn)) }
	create := func(language string) *customersDomain.Customer {
		c := &customersDomain.Customer{FirstName: "Ana", Invoicing: customersDomain.Invoicing{Language: language}}
		in(func(ctx context.Context) error {
			c.TenantID, c.DateCreated, c.DateModified = tenant.IDFromContext(ctx), time.Now(), time.Now()
			return repo.Create(ctx, c)
		})
		return c
	}
	type followed struct {
		before  string
		changed bool
	}
	follow := func(id, language string) followed {
		var f followed
		in(func(ctx context.Context) error {
			var err error
			f.before, f.changed, err = repo.FollowOrderLanguage(ctx, id, language)
			return err
		})
		return f
	}
	language := func(id string) string {
		var c *customersDomain.Customer
		in(func(ctx context.Context) error {
			var err error
			c, err = repo.FindByID(ctx, id)
			return err
		})
		return c.Invoicing.Language
	}

	ana := create("")
	assert.Equal(t, followed{"", true}, follow(ana.ID, "pt-BR"), "an empty language is filled")
	assert.Equal(t, followed{"pt-BR", true}, follow(ana.ID, "nl"), "and follows the next order's")
	assert.Equal(t, followed{"", false}, follow(ana.ID, "nl"), "the same: nothing")

	in(func(ctx context.Context) error { // an edit leaving the language as it is
		c, err := repo.FindByID(ctx, ana.ID)
		if err != nil {
			return err
		}
		c.CustomerNote = "rings twice"
		return repo.Update(ctx, c)
	})
	assert.Equal(t, followed{"nl", true}, follow(ana.ID, "en"), "still follows")

	in(func(ctx context.Context) error { // staff change it on the customer
		c, err := repo.FindByID(ctx, ana.ID)
		if err != nil {
			return err
		}
		c.Invoicing.Language = "pt-BR"
		return repo.Update(ctx, c)
	})
	assert.Equal(t, followed{"", false}, follow(ana.ID, "nl"), "set by hand: kept")
	assert.Equal(t, "pt-BR", language(ana.ID))

	bea := create("")
	follow(bea.ID, "pt-BR")
	in(func(ctx context.Context) error { _, err := repo.SetLanguages(ctx, []string{bea.ID}, "en"); return err })
	assert.Equal(t, followed{"", false}, follow(bea.ID, "nl"), "set by staff: kept")
	assert.Equal(t, "en", language(bea.ID))

	old := create("nl")
	assert.Equal(t, followed{"", false}, follow(old.ID, "pt-BR"), "a language it already had counts as set by hand")
}
