package incoming_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/incoming"
)

func TestNewEmail(t *testing.T) {
	at := time.Date(2026, 12, 3, 9, 0, 0, 0, time.FixedZone("CET", 3600))
	e := incoming.NewEmail("t", "k", " Jan  Voorbeeld\r\n<jan@example.com> ", strings.Repeat("é", 600), at, at)

	assert.Equal(t, "Jan Voorbeeld <jan@example.com>", e.From)
	assert.Equal(t, 500, len([]rune(e.Subject)))
	assert.Equal(t, time.UTC, e.ReceivedAt.Location())

	assert.Nil(t, incoming.NewEmail("t", "k", "", "", time.Time{}, at).ReceivedAt)
}
