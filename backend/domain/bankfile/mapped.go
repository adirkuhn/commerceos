package bankfile

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"github.com/adirkuhn/commerceos/domain/bank"
)

// ErrInvalidMapping is a CSV mapping that cannot read a file.
var ErrInvalidMapping = errors.New("the CSV column mapping is incomplete or invalid")

// DateFormats are the date layouts a mapped CSV may use, by name.
var DateFormats = map[string]string{
	"yyyy-mm-dd": "2006-01-02",
	"dd-mm-yyyy": "02-01-2006",
	"dd/mm/yyyy": "02/01/2006",
	"mm/dd/yyyy": "01/02/2006",
	"dd.mm.yyyy": "02.01.2006",
	"yyyymmdd":   "20060102",
}

// Delimiters are the separators a mapped CSV may use.
var Delimiters = []rune{',', ';', '\t', '|'}

// MaxSkipRows bounds the header rows a mapping skips.
const MaxSkipRows = 20

// CSVMapping says how a bank's own CSV export reads: which 0-based column
// holds what, the separator, the decimal mark and the date layout. The
// amount is one signed column, or a debit and a credit column.
type CSVMapping struct {
	Delimiter    rune
	DecimalComma bool
	DateFormat   string
	SkipRows     int
	Date         int
	Amount       *int
	Debit        *int
	Credit       *int
	Counterparty *int
	IBAN         *int
	Description  *int
	Reference    *int
	// Payout and Fee make it a payment provider's payout report (see
	// ParseMappedPayouts): the column naming the payout a row is settled
	// in, and the fee the provider kept on it. Unused for a statement.
	Payout *int
	Fee    *int
	// Type is a payout report's column saying what a row is (payment,
	// refund, chargeback, fee); optional.
	Type *int
}

// Validate checks the mapping can read a file.
func (m CSVMapping) Validate() error {
	okDelim := false
	for _, d := range Delimiters {
		okDelim = okDelim || d == m.Delimiter
	}
	_, okDate := DateFormats[m.DateFormat]
	split := m.Debit != nil && m.Credit != nil
	switch {
	case !okDelim, !okDate, m.Date < 0, m.SkipRows < 0, m.SkipRows > MaxSkipRows:
		return ErrInvalidMapping
	case (m.Amount != nil) == split, m.Amount == nil && (m.Debit == nil) != (m.Credit == nil):
		return ErrInvalidMapping
	}
	for _, c := range []*int{m.Amount, m.Debit, m.Credit, m.Counterparty, m.IBAN, m.Description, m.Reference, m.Payout, m.Fee, m.Type} {
		if c != nil && *c < 0 {
			return ErrInvalidMapping
		}
	}
	return nil
}

// RowError is a row of a mapped CSV that could not be read; Row counts
// from 1, header rows included.
type RowError struct {
	Row    int
	Reason string
}

func (e *RowError) Error() string { return fmt.Sprintf("row %d: %s", e.Row, e.Reason) }

// ParseMapped reads a CSV export with the shop's mapping. Empty rows and
// rows of zero are left out.
func ParseMapped(data []byte, m CSVMapping) ([]Entry, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	if len(data) > MaxSize {
		return nil, ErrInvalid
	}
	rows, err := readCSV(data, m.Delimiter)
	if err != nil {
		return nil, err
	}
	layout := DateFormats[m.DateFormat]
	var out []Entry
	for i, row := range rows {
		n := i + 1
		if i < m.SkipRows || blank(row) {
			continue
		}
		cell := func(c *int) (string, bool) {
			if c == nil {
				return "", true
			}
			if *c >= len(row) {
				return "", false
			}
			return strings.TrimSpace(row[*c]), true
		}
		date, ok := cell(&m.Date)
		if !ok {
			return nil, &RowError{n, "column missing"}
		}
		d, err := time.Parse(layout, date)
		if err != nil {
			return nil, &RowError{n, "date unreadable"}
		}
		amount, err := m.amount(cell)
		if err != nil {
			return nil, &RowError{n, err.Error()}
		}
		if amount == 0 {
			continue
		}
		e := Entry{Date: d, Amount: amount}
		for _, f := range []struct {
			c   *int
			dst *string
		}{{m.Counterparty, &e.ContraName}, {m.IBAN, &e.ContraAccount}, {m.Description, &e.Message}, {m.Reference, &e.TransactionID}} {
			v, ok := cell(f.c)
			if !ok {
				return nil, &RowError{n, "column missing"}
			}
			*f.dst = v
		}
		e.ContraAccount = bank.NormalizeIBAN(e.ContraAccount)
		out = append(out, e)
	}
	return out, nil
}

func (m CSVMapping) amount(cell func(*int) (string, bool)) (int64, error) {
	if m.Amount != nil {
		v, ok := cell(m.Amount)
		if !ok {
			return 0, errors.New("column missing")
		}
		return csvCents(v, m.DecimalComma)
	}
	debit, ok1 := cell(m.Debit)
	credit, ok2 := cell(m.Credit)
	if !ok1 || !ok2 {
		return 0, errors.New("column missing")
	}
	out, err := csvCents(debit, m.DecimalComma)
	if err != nil {
		return 0, err
	}
	in, err := csvCents(credit, m.DecimalComma)
	if err != nil {
		return 0, err
	}
	return abs(in) - abs(out), nil
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// signedCents reads an amount such as "-1.234,56" (decimal comma) or
// "+1,234.56"; an empty cell is zero.
func csvCents(s string, decimalComma bool) (int64, error) {
	s = strings.Map(func(r rune) rune {
		if r == ' ' || r == ' ' || r == '€' || r == '$' || r == '£' {
			return -1
		}
		return r
	}, s)
	if s == "" {
		return 0, nil
	}
	neg := false
	switch {
	case strings.HasPrefix(s, "-"):
		neg, s = true, s[1:]
	case strings.HasPrefix(s, "+"):
		s = s[1:]
	case strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")"):
		neg, s = true, s[1:len(s)-1]
	}
	if decimalComma {
		s = strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", ".")
	} else {
		s = strings.ReplaceAll(s, ",", "")
	}
	v, err := cents(s)
	if err != nil {
		return 0, errors.New("amount unreadable")
	}
	if neg {
		v = -v
	}
	return v, nil
}

func blank(row []string) bool {
	for _, c := range row {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

// readCSV splits a file into rows, reading Windows-1252 when it is not
// UTF-8.
func readCSV(data []byte, delim rune) ([][]string, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(data) {
		dec, err := charmap.Windows1252.NewDecoder().Bytes(data)
		if err != nil {
			return nil, ErrInvalid
		}
		data = dec
	}
	r := csv.NewReader(bytes.NewReader(data))
	r.Comma = delim
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	var rows [][]string
	for {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			return rows, nil
		}
		if err != nil {
			return nil, ErrInvalid
		}
		rows = append(rows, row)
	}
}

// PreviewCSV guesses a CSV's separator from its first line and returns its
// first rows, for the shop to map the columns.
func PreviewCSV(data []byte, maxRows int) (rune, [][]string, error) {
	if len(data) > MaxSize {
		return 0, nil, ErrInvalid
	}
	trimmed := bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	first, _, _ := bytes.Cut(trimmed, []byte("\n"))
	sep, best := ',', 0
	for _, d := range Delimiters {
		if n := bytes.Count(first, []byte(string(d))); n > best {
			sep, best = d, n
		}
	}
	rows, err := readCSV(trimmed, sep)
	if err != nil {
		return 0, nil, err
	}
	if len(rows) == 0 {
		return 0, nil, ErrInvalid
	}
	if len(rows) > maxRows {
		rows = rows[:maxRows]
	}
	return sep, rows, nil
}
