package messagecenter

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/locale"
)

// #409 phase 3: every notification emailed to the team goes in one
// Message Center frame: its title, message and a link to open it.
func TestStaffNotificationEmail_IsABuiltInTemplateWithoutARule(t *testing.T) {
	for _, lang := range Languages {
		d := documentDefault(t, DefaultStaffNotification, lang)
		assert.Equal(t, SentWithNotifications, d.SentWith)
		assert.Equal(t, CategoryStaff, d.Template.Category)
		trigger, sentWith, ok := SelfSentEmailFor(DefaultStaffNotification)
		require.True(t, ok)
		assert.Equal(t, SentWithNotifications, sentWith)
		assert.False(t, ValidTriggerSubject(trigger), "no rule fires on it")
	}
	assert.True(t, CategoryStaff.Valid())
}

func staffData() map[string]any {
	return map[string]any{"title": "Import completed", "message": "Imported 3 products", "link": "https://admin.example/sync-log", "store_name": "Shop"}
}

func TestStaffNotificationEmail_SaysTheNotificationAndLinksToIt(t *testing.T) {
	d := documentDefault(t, DefaultStaffNotification, locale.English)

	assert.Equal(t, "CommerceOS: Import completed", render(d.Template.Subject, staffData()))
	body := render(d.Template.Body, staffData())
	for _, want := range []string{"<strong>Import completed</strong>", "Imported 3 products", `href="https://admin.example/sync-log"`, "Open in CommerceOS", "Settings, Notifications"} {
		assert.Contains(t, body, want)
	}
	assert.Equal(t, "Import completed\n\nImported 3 products\n\nOpen in CommerceOS: https://admin.example/sync-log\n\n"+
		"You get this because of your notification settings in CommerceOS (Settings, Notifications).", render(d.Template.TextBody, staffData()))
}

func TestStaffNotificationEmail_WithoutALinkOrMessageHasNeither(t *testing.T) {
	d := documentDefault(t, DefaultStaffNotification, locale.Dutch)
	data := staffData()
	data["link"], data["message"] = "", ""

	body := render(d.Template.Body, data)
	assert.NotContains(t, body, "Openen in CommerceOS")
	assert.NotContains(t, body, "<a href")
	assert.Equal(t, "Import completed\n\nJe ontvangt dit vanwege je meldingsinstellingen in CommerceOS (Instellingen, Meldingen).", render(d.Template.TextBody, data))
}
