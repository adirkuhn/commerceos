package repositories

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewProductSearch_splitsOnWhitespaceOnceEachWord(t *testing.T) {
	for _, blank := range []string{"", "   ", "\t\n"} {
		assert.Nil(t, newProductSearch(&blank), "%q", blank)
	}
	assert.Nil(t, newProductSearch(nil))

	text := "  gr\tApp  gr APP pão "
	s := newProductSearch(&text)
	require.NotNil(t, s)
	assert.Equal(t, "gr App gr APP pão", s.query)
	assert.Equal(t, []string{"gr", "App", "pão"}, s.words, "each word once, case-insensitively")

	where, args := s.where()
	assert.Equal(t, 3, strings.Count(where, "product_search_ids(?)"), "every word must match")
	assert.Equal(t, 2, strings.Count(where, " AND "))
	assert.Equal(t, []any{"gr", "App", "pão"}, args)
}

func TestProductSearch_orderBy_placeholdersMatchValues(t *testing.T) {
	text := "a.b gr"
	expr := newProductSearch(&text).orderBy()
	assert.Equal(t, strings.Count(expr.SQL, "?"), len(expr.Vars))
	assert.Equal(t, []any{"a.b gr", "a.b gr%", `a\.b`, "gr", "a.b gr"}, expr.Vars, "a word is a literal in the word-start pattern")
}
