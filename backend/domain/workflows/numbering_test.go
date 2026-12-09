package workflows_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/adirkuhn/commerceos/domain/workflows"
)

func TestNumberFormat_Number(t *testing.T) {
	cases := []struct {
		format string
		year   int
		seq    int
		want   string
	}{
		{workflows.StandardNumberFormat, 2026, 1, "2026-0001"},
		{workflows.StandardNumberFormat, 2026, 12345, "2026-12345"},
		{"INV{number}", 2026, 7, "INV7"},
		{"{year}/B/{number:3}", 2027, 42, "2027/B/042"},
		{"S-{number:6}", 2026, 3, "S-000003"},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, workflows.NumberFormat(tc.format).Number(tc.year, tc.seq), tc.format)
	}
}

func TestNumberFormat_YearlyOnlyWithAYear(t *testing.T) {
	assert.True(t, workflows.NumberFormat("{year}-{number:4}").Yearly())
	assert.False(t, workflows.NumberFormat("INV{number}").Yearly())
	assert.Equal(t, 2026, workflows.NumberFormat("{year}{number}").SeriesYear(2026))
	assert.Equal(t, 0, workflows.NumberFormat("INV{number}").SeriesYear(2026), "one series for all years")
}

func TestNumberFormat_Check(t *testing.T) {
	for _, ok := range []string{"{year}-{number:4}", "INV{number}", "{number}", "A.B_C/{year}-{number:9}"} {
		assert.NoError(t, workflows.NumberFormat(ok).Check(), ok)
	}
	refused := map[string]string{
		"":                     "empty",
		"{year}":               "no number",
		"{number}{number}":     "two numbers",
		"{year}{year}{number}": "two years",
		"{number:0}":           "no digits",
		"{number:10}":          "too many digits",
		"{month}{number}":      "unknown token",
		"INV {number}":         "space",
		"INV#{number}":         "odd character",
		"{number":              "open brace",
		"ABCDEFGHIJKLMNOPQRSTUVWXYZABCDEFGHIJKLMN{number}": "too long",
	}
	for format, why := range refused {
		assert.ErrorIs(t, workflows.NumberFormat(format).Check(), workflows.ErrInvalidNumberFormat, why)
	}
}

func TestRevise_KeepsTheNumberFormat(t *testing.T) {
	w, err := workflows.New("t-1", workflows.Input{Name: "Export", PaymentTermDays: 30, NumberFormat: " EX{year}-{number:3} "}, now)
	assert.NoError(t, err)
	assert.Equal(t, workflows.NumberFormat("EX{year}-{number:3}"), w.NumberFormat)

	w, err = workflows.New("t-1", workflows.Input{Name: "Plain", PaymentTermDays: 30}, now)
	assert.NoError(t, err)
	assert.Equal(t, workflows.NumberFormat(workflows.StandardNumberFormat), w.NumberFormat, "left empty: the standard format")

	_, err = workflows.New("t-1", workflows.Input{Name: "Bad", NumberFormat: "{year}"}, now)
	assert.ErrorIs(t, err, workflows.ErrInvalidNumberFormat)

	assert.Equal(t, workflows.NumberFormat(workflows.StandardNumberFormat), workflows.Standard("t-1").NumberFormat)
}
