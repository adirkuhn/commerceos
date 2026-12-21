package contentdisposition_test

import (
	"mime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/infrastructure/contentdisposition"
)

func TestFormat(t *testing.T) {
	cases := []struct {
		name, disposition, file, want string
	}{
		{"ascii", "inline", "Acme BV - 2026-3153.pdf",
			`inline; filename="Acme BV - 2026-3153.pdf"; filename*=UTF-8''Acme%20BV%20-%202026-3153.pdf`},
		{"accents", "attachment", "Café Zé - 1.xml",
			`attachment; filename="Cafe Ze - 1.xml"; filename*=UTF-8''Caf%C3%A9%20Z%C3%A9%20-%201.xml`},
		{"emoji", "attachment", "Bakery 🍞 - 7.pdf",
			`attachment; filename="Bakery - 7.pdf"; filename*=UTF-8''Bakery%20%F0%9F%8D%9E%20-%207.pdf`},
		{"quotes and backslashes", "attachment", `a"b\c.pdf`,
			`attachment; filename="a_b_c.pdf"; filename*=UTF-8''a%22b%5Cc.pdf`},
		{"nothing ascii", "attachment", "Ωμέγα.pdf",
			`attachment; filename="file.pdf"; filename*=UTF-8''%CE%A9%CE%BC%CE%AD%CE%B3%CE%B1.pdf`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := contentdisposition.Format(c.disposition, c.file)
			assert.Equal(t, c.want, got)
			// What a reader of the header makes of it: the UTF-8 name.
			d, params, err := mime.ParseMediaType(got)
			require.NoError(t, err)
			assert.Equal(t, c.disposition, d)
			assert.Equal(t, c.file, params["filename"])
		})
	}
}
