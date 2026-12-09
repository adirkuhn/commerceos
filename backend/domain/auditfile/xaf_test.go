package auditfile_test

import (
	"bytes"
	"encoding/xml"
	"io"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/domain/auditfile"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/vat"
)

func d(m time.Month, day int) time.Time { return time.Date(2026, m, day, 0, 0, 0, 0, time.UTC) }
func str(s string) *string              { return &s }

func input() auditfile.Input {
	return auditfile.Input{
		Year:     periods.Year{ID: "y", Start: d(1, 1), End: d(12, 31)},
		Currency: "EUR", Created: time.Date(2027, 2, 1, 10, 0, 0, 0, time.UTC), Software: "CommerceOS", Version: "1.0", Language: "en",
		Company: auditfile.Company{Ident: "12345678", Name: "Example Shop B.V.", TaxCountry: "NL", TaxRegIdent: "NL123456782B01",
			Address: auditfile.Address{Street: "Voorbeeldstraat", Number: "1", PostalCode: "1234 AB", City: "Amsterdam", Country: "NL"}},
		Accounts: []ledger.Account{
			{ID: "bank", Code: "1100", Name: "Bank", Type: ledger.LiquidAssets},
			{ID: "deb", Code: "1300", Name: "Debtors", Type: ledger.CurrentAssets},
			{ID: "cap", Code: "0500", Name: "Capital", Type: ledger.Equity},
			{ID: "vat", Code: "1600", Name: "VAT & owed", Type: ledger.CurrentLiabilities},
			{ID: "sales", Code: "8000", Name: "Sales", Type: ledger.Revenue},
		},
		VATCodes: []vat.Code{{ID: "v21", Key: "sales_high", Name: "21% VAT", Kind: vat.Sales, RateBasisPoints: 2100}},
		Parties:  []auditfile.Party{{ID: "c1", Name: "Jan Voorbeeld", Customer: true, Country: "NL"}},
		Opening:  []auditfile.OpeningLine{{AccountID: "bank", AmountMinor: 100000}, {AccountID: "cap", AmountMinor: -100000}},
		Entries: []journal.Entry{
			{ID: "e1", Kind: journal.KindAuto, Date: d(3, 5), Description: "Invoice 2026-0001",
				Source: &journal.Source{Type: "sales_invoice", ID: "inv1", Version: 1},
				Lines: []journal.Line{
					{AccountID: "deb", AmountMinor: 12100, CustomerID: str("c1")},
					{AccountID: "sales", AmountMinor: -10000, VATCodeID: str("v21")},
					{AccountID: "vat", AmountMinor: -2100, VATCodeID: str("v21")},
				}},
			{ID: "e2", Kind: journal.KindAuto, Date: d(3, 20), Description: "Bank",
				Source: &journal.Source{Type: "bank_transaction", ID: "bt1", Version: 1},
				Lines:  []journal.Line{{AccountID: "bank", AmountMinor: 12100}, {AccountID: "deb", AmountMinor: -12100, CustomerID: str("c1")}}},
			{ID: "e3", Kind: journal.KindManual, Date: d(11, 30), Description: "Correction",
				Lines: []journal.Line{{AccountID: "sales", AmountMinor: 500}, {AccountID: "cap", AmountMinor: -500}}},
			{ID: "e4", Kind: journal.KindReversal, Date: d(12, 1), Description: "Reversal of Invoice 2026-0001", ReversesID: "e1",
				Lines: []journal.Line{
					{AccountID: "deb", AmountMinor: -12100, CustomerID: str("c1")},
					{AccountID: "sales", AmountMinor: 10000},
					{AccountID: "vat", AmountMinor: 2100},
				}},
		},
	}
}

func write(t *testing.T, in auditfile.Input) []byte {
	t.Helper()
	var b bytes.Buffer
	require.NoError(t, auditfile.Write(&b, in))
	return b.Bytes()
}

// children lists the names of path's child elements in document order;
// path is a chain of element names from the root.
func children(t *testing.T, doc []byte, path ...string) [][]string {
	t.Helper()
	dec := xml.NewDecoder(bytes.NewReader(doc))
	var stack []string
	var out [][]string
	var cur []string
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		require.NoError(t, err, "well-formed")
		switch el := tok.(type) {
		case xml.StartElement:
			if equal(stack, path) {
				cur = append(cur, el.Name.Local)
			}
			stack = append(stack, el.Name.Local)
			if equal(stack, path) {
				cur = nil
			}
		case xml.EndElement:
			if equal(stack, path) {
				out = append(out, cur)
			}
			stack = stack[:len(stack)-1]
		}
	}
	return out
}

func equal(a, b []string) bool { return strings.Join(a, "/") == strings.Join(b, "/") }

// The element order of XAF 3.2's sequences, as far as this file uses
// them (optional elements may be absent, never out of order).
var sequences = map[string][]string{
	"auditfile":                       {"header", "company"},
	"auditfile/header":                {"fiscalYear", "startDate", "endDate", "curCode", "dateCreated", "softwareDesc", "softwareVersion"},
	"auditfile/company":               {"companyIdent", "companyName", "taxRegistrationCountry", "taxRegIdent", "streetAddress", "customersSuppliers", "generalLedger", "vatCodes", "periods", "openingBalance", "transactions"},
	"auditfile/company/streetAddress": {"streetname", "number", "city", "postalCode", "country"},
	"auditfile/company/customersSuppliers/customerSupplier":     {"custSupID", "custSupName", "custSupTp", "taxRegIdent", "country"},
	"auditfile/company/generalLedger/ledgerAccount":             {"accID", "accDesc", "accTp"},
	"auditfile/company/vatCodes/vatCode":                        {"vatID", "vatDesc"},
	"auditfile/company/periods/period":                          {"periodNumber", "periodDesc", "startDatePeriod", "endDatePeriod"},
	"auditfile/company/openingBalance":                          {"opBalDate", "opBalDesc", "linesCount", "totalDebit", "totalCredit", "obLine"},
	"auditfile/company/openingBalance/obLine":                   {"nr", "accID", "amnt", "amntTp"},
	"auditfile/company/transactions":                            {"linesCount", "totalDebit", "totalCredit", "journal"},
	"auditfile/company/transactions/journal":                    {"jrnID", "desc", "jrnTp", "transaction"},
	"auditfile/company/transactions/journal/transaction":        {"nr", "desc", "periodNumber", "trDt", "amnt", "amntTp", "sourceID", "trLine"},
	"auditfile/company/transactions/journal/transaction/trLine": {"nr", "accID", "docRef", "effDate", "desc", "amnt", "amntTp", "custSupID"},
}

var required = map[string][]string{
	"auditfile/header":  {"fiscalYear", "startDate", "endDate", "curCode", "dateCreated", "softwareDesc", "softwareVersion"},
	"auditfile/company": {"companyName", "taxRegistrationCountry", "generalLedger", "periods"},
	"auditfile/company/generalLedger/ledgerAccount":             {"accID", "accDesc", "accTp"},
	"auditfile/company/periods/period":                          {"periodNumber", "startDatePeriod", "endDatePeriod"},
	"auditfile/company/transactions/journal":                    {"jrnID", "desc", "jrnTp"},
	"auditfile/company/transactions/journal/transaction":        {"nr", "periodNumber", "trDt", "amnt", "amntTp"},
	"auditfile/company/transactions/journal/transaction/trLine": {"nr", "accID", "docRef", "effDate", "amnt", "amntTp"},
}

func inOrder(t *testing.T, got, order []string, path string) {
	t.Helper()
	pos := -1
	for _, name := range got {
		i := -1
		for j, o := range order {
			if o == name {
				i = j
			}
		}
		require.NotEqual(t, -1, i, "%s: unexpected element %s", path, name)
		require.GreaterOrEqual(t, i, pos, "%s: %s out of order in %v", path, name, got)
		pos = i
	}
}

func TestWrite_followsTheSchemasSequences(t *testing.T) {
	doc := write(t, input())
	assert.True(t, bytes.HasPrefix(doc, []byte(`<?xml version="1.0" encoding="UTF-8"?>`)))
	assert.Contains(t, string(doc), `<auditfile xmlns="http://www.auditfiles.nl/XAF/3.2">`)
	for path, order := range sequences {
		els := children(t, doc, strings.Split(path, "/")...)
		require.NotEmpty(t, els, path)
		for _, got := range els {
			inOrder(t, got, order, path)
			for _, r := range required[path] {
				assert.Contains(t, got, r, "%s needs %s", path, r)
			}
		}
	}
}

// The parts of the file read back, to check its sums.
type file struct {
	Header struct {
		FiscalYear string `xml:"fiscalYear"`
		StartDate  string `xml:"startDate"`
		EndDate    string `xml:"endDate"`
		CurCode    string `xml:"curCode"`
	} `xml:"header"`
	Company struct {
		Ledger []struct {
			AccID string `xml:"accID"`
			AccTp string `xml:"accTp"`
		} `xml:"generalLedger>ledgerAccount"`
		CustSup []struct {
			ID string `xml:"custSupID"`
			Tp string `xml:"custSupTp"`
		} `xml:"customersSuppliers>customerSupplier"`
		Periods []struct {
			Nr    int    `xml:"periodNumber"`
			Start string `xml:"startDatePeriod"`
			End   string `xml:"endDatePeriod"`
		} `xml:"periods>period"`
		Opening struct {
			LinesCount  int    `xml:"linesCount"`
			TotalDebit  string `xml:"totalDebit"`
			TotalCredit string `xml:"totalCredit"`
			Lines       []line `xml:"obLine"`
		} `xml:"openingBalance"`
		Transactions struct {
			LinesCount  int    `xml:"linesCount"`
			TotalDebit  string `xml:"totalDebit"`
			TotalCredit string `xml:"totalCredit"`
			Journals    []struct {
				ID           string `xml:"jrnID"`
				Tp           string `xml:"jrnTp"`
				Transactions []struct {
					Nr     string `xml:"nr"`
					Period int    `xml:"periodNumber"`
					Date   string `xml:"trDt"`
					Amnt   string `xml:"amnt"`
					AmntTp string `xml:"amntTp"`
					Lines  []line `xml:"trLine"`
				} `xml:"transaction"`
			} `xml:"journal"`
		} `xml:"transactions"`
	} `xml:"company"`
}

type line struct {
	AccID     string `xml:"accID"`
	DocRef    string `xml:"docRef"`
	Amnt      string `xml:"amnt"`
	AmntTp    string `xml:"amntTp"`
	CustSupID string `xml:"custSupID"`
}

func cents(t *testing.T, s string) int64 {
	t.Helper()
	require.Regexp(t, `^\d+\.\d{2}$`, s, "amounts are positive with two decimals")
	f, err := strconv.ParseFloat(s, 64)
	require.NoError(t, err)
	return int64(f*100 + 0.5)
}

func signed(t *testing.T, l line) int64 {
	if l.AmntTp == "C" {
		return -cents(t, l.Amnt)
	}
	require.Equal(t, "D", l.AmntTp)
	return cents(t, l.Amnt)
}

func TestWrite_sumsAndReferencesAddUp(t *testing.T) {
	var f file
	require.NoError(t, xml.Unmarshal(write(t, input()), &f))

	assert.Equal(t, "2026", f.Header.FiscalYear)
	assert.Equal(t, "2026-01-01", f.Header.StartDate)
	assert.Equal(t, "2026-12-31", f.Header.EndDate)
	assert.Equal(t, "EUR", f.Header.CurCode)

	accounts := map[string]string{}
	for _, a := range f.Company.Ledger {
		accounts[a.AccID] = a.AccTp
	}
	assert.Equal(t, map[string]string{"1100": "B", "1300": "B", "0500": "B", "1600": "B", "8000": "P"}, accounts)
	require.Len(t, f.Company.CustSup, 1)
	assert.Equal(t, "C", f.Company.CustSup[0].Tp)

	require.Len(t, f.Company.Periods, 12, "a period per month")
	assert.Equal(t, "2026-02-01", f.Company.Periods[1].Start)
	assert.Equal(t, "2026-02-28", f.Company.Periods[1].End)

	ob := f.Company.Opening
	assert.Equal(t, 2, ob.LinesCount)
	assert.Equal(t, "1000.00", ob.TotalDebit)
	assert.Equal(t, "1000.00", ob.TotalCredit)
	var obSum int64
	for _, l := range ob.Lines {
		obSum += signed(t, l)
		assert.Contains(t, accounts, l.AccID)
	}
	assert.Zero(t, obSum)

	tr := f.Company.Transactions
	var count int
	var debit, credit int64
	journals := map[string]string{}
	for _, j := range tr.Journals {
		journals[j.ID] = j.Tp
		for _, x := range j.Transactions {
			var sum, dr int64
			for _, l := range x.Lines {
				count++
				v := signed(t, l)
				sum += v
				if v > 0 {
					debit, dr = debit+v, dr+v
				} else {
					credit -= v
				}
				assert.Contains(t, accounts, l.AccID, "every line's account is in the ledger")
				assert.NotEmpty(t, l.DocRef)
				if l.CustSupID != "" {
					assert.Equal(t, "c1", l.CustSupID)
				}
			}
			assert.Zero(t, sum, "transaction %s balances", x.Nr)
			assert.Equal(t, dr, cents(t, x.Amnt), "a transaction's amount is its debits")
			assert.Equal(t, "D", x.AmntTp)
			assert.GreaterOrEqual(t, x.Period, 1)
			assert.LessOrEqual(t, x.Period, 12)
		}
	}
	assert.Equal(t, count, tr.LinesCount)
	assert.Equal(t, debit, cents(t, tr.TotalDebit))
	assert.Equal(t, credit, cents(t, tr.TotalCredit))
	assert.Equal(t, map[string]string{"S": "S", "B": "B", "M": "M"}, journals, "sales, bank and memorial")

	for _, j := range tr.Journals {
		if j.ID == "S" {
			require.Len(t, j.Transactions, 2, "a reversal goes in the journal of what it reverses")
			assert.Equal(t, 3, j.Transactions[0].Period)
			assert.Equal(t, "2026-03-05", j.Transactions[0].Date)
			assert.Equal(t, 12, j.Transactions[1].Period)
		}
	}
}

func TestWrite_escapesTextAndLeavesOutEmptyParts(t *testing.T) {
	in := input()
	in.Parties, in.Opening, in.Entries, in.VATCodes = nil, nil, nil, nil
	in.Company.Ident, in.Company.TaxRegIdent = "", ""
	doc := string(write(t, in))
	assert.Contains(t, doc, "VAT &amp; owed")
	for _, el := range []string{"<customersSuppliers>", "<openingBalance>", "<transactions>", "<vatCodes>", "<companyIdent>", "<taxRegIdent>"} {
		assert.NotContains(t, doc, el)
	}
	assert.Contains(t, doc, "<generalLedger>")
}

func TestWrite_refusesAnUnbalancedOpening(t *testing.T) {
	in := input()
	in.Opening = in.Opening[:1]
	assert.ErrorIs(t, auditfile.Write(io.Discard, in), auditfile.ErrUnbalanced)
}

func TestWrite_refusesAnEntryOnAnUnknownAccount(t *testing.T) {
	in := input()
	in.Entries[2].Lines[0].AccountID = "gone"
	assert.ErrorIs(t, auditfile.Write(io.Discard, in), auditfile.ErrUnknownAccount)
}
