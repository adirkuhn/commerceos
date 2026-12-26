package messagecenter

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/locale"
)

// Every language has every text of the packing changes messages: a
// missing one would fall back to English without anyone noticing.
func TestItemsChangedTexts_everyLanguageHasEveryText(t *testing.T) {
	for _, lang := range []locale.Locale{locale.English, locale.Dutch, locale.Portuguese} {
		texts, ok := itemsChangedTextsByLocale[lang]
		require.True(t, ok, "no packing changes texts in %s", lang)
		assertAllSet(t, reflect.ValueOf(texts), string(lang))
	}
	assert.Len(t, itemsChangedTextsByLocale, 3)
}

func assertAllSet(t *testing.T, v reflect.Value, path string) {
	t.Helper()
	switch v.Kind() {
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			assertAllSet(t, v.Field(i), path+"."+v.Type().Field(i).Name)
		}
	case reflect.String:
		assert.NotEmpty(t, v.String(), "missing text %s", path)
	}
}
