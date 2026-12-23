package storedfiles

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIsPrivate(t *testing.T) {
	assert.True(t, IsPrivate("private:t/x.pdf"))
	assert.False(t, IsPrivate("https://media.example.com/t/x.pdf"))
	assert.False(t, IsPrivate(""))
}

func TestLocationsAreDistinct(t *testing.T) {
	seen := map[Location]bool{}
	for _, l := range Locations {
		assert.False(t, seen[l], l)
		seen[l] = true
	}
	assert.Len(t, seen, 7)
}
