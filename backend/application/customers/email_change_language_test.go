package customers_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appcustomers "github.com/adirkuhn/commerceos/application/customers"
)

// #386: the email change emails go in the customer's latest order's
// language, else their own, else the shop's -- not English while one is
// known.
func TestEmailChange_mailsInTheLanguageKnown(t *testing.T) {
	for _, tc := range []struct {
		name, own string
		langs     replyLangs
		confirm   string
		notice    string
	}{
		{"the latest order's", "pt-BR", replyLangs{latest: map[string]string{"c-1": "nl"}, shop: "en"}, "Bevestig je nieuwe e-mailadres", "Je e-mailadres is gewijzigd"},
		{"the shop's", "", replyLangs{shop: "pt-BR"}, "Confirme seu novo e-mail", "Seu e-mail foi alterado"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			w := newEmailWorld()
			w.customers["c-1"].Invoicing.Language = tc.own
			deps := func(txs int) appcustomers.EmailChangeDeps {
				d := w.deps(t, txs)
				d.Languages = tc.langs
				return d
			}

			e, err := appcustomers.NewRequestEmailChangeUseCase(deps(1)).Execute(ctx, "c-1", "ana@new.example", "user-1")
			require.NoError(t, err)
			assert.Equal(t, tc.confirm, w.mails[0].Subject)

			require.NoError(t, appcustomers.NewConfirmEmailChangeUseCase(deps(2)).Execute(ctx, w.tokenOf(t)))
			_, err = appcustomers.NewDecideEmailChangeUseCase(deps(1)).Approve(ctx, "c-1", e.ID, "user-2")
			require.NoError(t, err)
			assert.Equal(t, tc.notice, w.mails[len(w.mails)-1].Subject)
		})
	}
}

// #409: the email change's emails are the shop's Message Center
// templates: the shop's look, the customer's first name, the link as a
// button that the sent-message history does not keep.
func TestEmailChange_mailsAreTheTemplatesWithoutTheLinkKept(t *testing.T) {
	ctx := context.Background()
	w := newEmailWorld()

	e, err := appcustomers.NewRequestEmailChangeUseCase(w.deps(t, 1)).Execute(ctx, "c-1", "ana@new.example", "user-1")
	require.NoError(t, err)
	link := w.mails[0]
	assert.Contains(t, link.HTMLBody, "Olá Ana,")
	assert.Contains(t, link.HTMLBody, `href="`+"https://app.example/e/"+w.tokenOf(t)+`"`)
	assert.Contains(t, link.HTMLBody, "vale 48 horas")
	assert.Contains(t, link.Body, "https://app.example/e/"+w.tokenOf(t), "the plain text has the link")
	assert.NotContains(t, link.Kept.Body, w.tokenOf(t), "the history keeps it without the working link")
	assert.Equal(t, "c-1", link.Kept.CustomerID)

	require.NoError(t, appcustomers.NewConfirmEmailChangeUseCase(w.deps(t, 2)).Execute(ctx, w.tokenOf(t)))
	_, err = appcustomers.NewDecideEmailChangeUseCase(w.deps(t, 1)).Approve(ctx, "c-1", e.ID, "user-2")
	require.NoError(t, err)
	notice := w.mails[len(w.mails)-1]
	assert.Equal(t, "ana@old.example", notice.To)
	assert.Contains(t, notice.Body, "Seu e-mail conosco agora é ana@new.example.")
}
