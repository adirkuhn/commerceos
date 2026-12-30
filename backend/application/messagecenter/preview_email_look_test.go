package messagecenter_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	settingsDomain "github.com/adirkuhn/commerceos/domain/settings"
)

func outForDeliveryPreview(t *testing.T, uc *appmc.PreviewTemplateUseCase, color string) *appmc.PreviewTemplate {
	t.Helper()
	d, ok := mcDomain.DefaultTemplateFor(mcDomain.DefaultShipmentOutForDelivery, locale.Dutch)
	require.True(t, ok)
	out, err := uc.Execute(context.Background(), appmc.PreviewTemplateInput{
		TriggerSubject: d.TriggerSubject, Subject: d.Template.Subject, Body: d.Template.Body, TextBody: d.Template.TextBody,
		Language: locale.Dutch, BrandColor: color,
	})
	require.NoError(t, err)
	return out
}

// #387: the preview shows the shop's saved look, or an unsaved colour the
// settings are trying; and the parcel's expected time from the samples.
func TestPreviewTemplate_showsTheEmailLook(t *testing.T) {
	profile := fixedProfile{&settingsDomain.CompanyProfile{TradingName: "Example Shop"}}

	out := outForDeliveryPreview(t, appmc.NewPreviewTemplateUseCase(newMockGormDB(t, 1), profile), "")
	assert.Contains(t, out.HTML, "background-color:#1f2937;color:#ffffff")
	assert.Contains(t, out.HTML, "Verwacht tussen 17:15 en 19:45.")
	assert.Contains(t, out.Text, "Verwacht tussen 17:15 en 19:45.")

	saved := fixedLook{mcDomain.EmailLook{Color: "#00a86b", LogoURL: "https://cdn.example/logo.png"}}
	uc := appmc.NewPreviewTemplateUseCase(newMockGormDB(t, 2), profile).WithEmailLook(saved)
	out = outForDeliveryPreview(t, uc, "")
	assert.Contains(t, out.HTML, "background-color:#00a86b;color:#111111")
	assert.Contains(t, out.HTML, `<img src="https://cdn.example/logo.png" alt="Example Shop"`)

	out = outForDeliveryPreview(t, uc, "#FFD60A")
	assert.Contains(t, out.HTML, "background-color:#ffd60a;color:#111111", "the colour being tried")
	assert.Contains(t, out.HTML, `<img src="https://cdn.example/logo.png"`)
}

func TestPreviewTemplate_refusesAnUnsafeColour(t *testing.T) {
	uc := appmc.NewPreviewTemplateUseCase(newMockGormDB(t, 0), fixedProfile{})
	_, err := uc.Execute(context.Background(), appmc.PreviewTemplateInput{TriggerSubject: mcDomain.TriggerShipmentStage, BrandColor: "red;background:url(x)"})
	assert.ErrorIs(t, err, mcDomain.ErrBrandColorInvalid)
}
