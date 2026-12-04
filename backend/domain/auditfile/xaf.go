// Package auditfile writes a financial year of the books as an XML
// Auditfile Financieel (XAF) 3.2, the Dutch standard export an
// accountant or the tax office reads into their own software. It is
// written from the published schema's element names and order.
package auditfile

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/periods"
	"github.com/adirkuhn/commerceos/domain/vat"
)

// Namespace is XAF 3.2's.
const Namespace = "http://www.auditfiles.nl/XAF/3.2"

var (
	// ErrUnbalanced: the opening balance or an entry does not add up to
	// zero, which the books never allow; the file would be refused.
	ErrUnbalanced = errors.New("auditfile: unbalanced")
	// ErrUnknownAccount: a line is on an account not in the chart.
	ErrUnknownAccount = errors.New("auditfile: line on an unknown account")
)

// Address is the company's street address.
type Address struct {
	Street, Number, PostalCode, City, Country string
}

// Company is the shop as its company profile has it.
type Company struct {
	// Ident is the chamber of commerce number.
	Ident       string
	Name        string
	TaxCountry  string
	TaxRegIdent string
	Address     Address
}

// Party is a customer or supplier the year's lines name.
type Party struct {
	ID       string
	Name     string
	Customer bool
	Supplier bool
	// TaxRegIdent is its VAT number, if known.
	TaxRegIdent string
	Country     string
}

// OpeningLine is an account's balance at the start of the year.
type OpeningLine struct {
	AccountID   string
	AmountMinor int64
}

// Input is everything the file holds. Amounts are minor units of
// Currency, which has two decimals.
type Input struct {
	Year              periods.Year
	Currency          string
	Created           time.Time
	Software, Version string
	// Language names the journals and periods: en, nl or pt-BR.
	Language string
	Company  Company
	Accounts []ledger.Account
	VATCodes []vat.Code
	Parties  []Party
	Opening  []OpeningLine
	// Entries are the year's entries, oldest first.
	Entries []journal.Entry
}

type xFile struct {
	XMLName xml.Name `xml:"auditfile"`
	Xmlns   string   `xml:"xmlns,attr"`
	Header  xHeader  `xml:"header"`
	Company xCompany `xml:"company"`
}

type xHeader struct {
	FiscalYear      string `xml:"fiscalYear"`
	StartDate       string `xml:"startDate"`
	EndDate         string `xml:"endDate"`
	CurCode         string `xml:"curCode"`
	DateCreated     string `xml:"dateCreated"`
	SoftwareDesc    string `xml:"softwareDesc"`
	SoftwareVersion string `xml:"softwareVersion"`
}

type xCompany struct {
	CompanyIdent           string         `xml:"companyIdent,omitempty"`
	CompanyName            string         `xml:"companyName"`
	TaxRegistrationCountry string         `xml:"taxRegistrationCountry"`
	TaxRegIdent            string         `xml:"taxRegIdent,omitempty"`
	StreetAddress          *xAddress      `xml:"streetAddress,omitempty"`
	CustomersSuppliers     *xCustSups     `xml:"customersSuppliers,omitempty"`
	GeneralLedger          xLedger        `xml:"generalLedger"`
	VatCodes               *xVatCodes     `xml:"vatCodes,omitempty"`
	Periods                xPeriods       `xml:"periods"`
	OpeningBalance         *xOpening      `xml:"openingBalance,omitempty"`
	Transactions           *xTransactions `xml:"transactions,omitempty"`
}

type xAddress struct {
	Streetname string `xml:"streetname,omitempty"`
	Number     string `xml:"number,omitempty"`
	City       string `xml:"city,omitempty"`
	PostalCode string `xml:"postalCode,omitempty"`
	Country    string `xml:"country,omitempty"`
}

type xCustSups struct {
	List []xCustSup `xml:"customerSupplier"`
}

type xCustSup struct {
	ID          string `xml:"custSupID"`
	Name        string `xml:"custSupName"`
	Tp          string `xml:"custSupTp"`
	TaxRegIdent string `xml:"taxRegIdent,omitempty"`
	Country     string `xml:"country,omitempty"`
}

type xLedger struct {
	Accounts []xAccount `xml:"ledgerAccount"`
}

type xAccount struct {
	ID   string `xml:"accID"`
	Desc string `xml:"accDesc"`
	Tp   string `xml:"accTp"`
}

type xVatCodes struct {
	List []xVatCode `xml:"vatCode"`
}

type xVatCode struct {
	ID   string `xml:"vatID"`
	Desc string `xml:"vatDesc"`
}

type xPeriods struct {
	List []xPeriod `xml:"period"`
}

type xPeriod struct {
	Nr    int    `xml:"periodNumber"`
	Desc  string `xml:"periodDesc"`
	Start string `xml:"startDatePeriod"`
	End   string `xml:"endDatePeriod"`
}

type xOpening struct {
	Date        string    `xml:"opBalDate"`
	Desc        string    `xml:"opBalDesc"`
	LinesCount  int       `xml:"linesCount"`
	TotalDebit  string    `xml:"totalDebit"`
	TotalCredit string    `xml:"totalCredit"`
	Lines       []xObLine `xml:"obLine"`
}

type xObLine struct {
	Nr     int    `xml:"nr"`
	AccID  string `xml:"accID"`
	Amnt   string `xml:"amnt"`
	AmntTp string `xml:"amntTp"`
}

type xTransactions struct {
	LinesCount  int        `xml:"linesCount"`
	TotalDebit  string     `xml:"totalDebit"`
	TotalCredit string     `xml:"totalCredit"`
	Journals    []xJournal `xml:"journal"`
}

type xJournal struct {
	ID           string         `xml:"jrnID"`
	Desc         string         `xml:"desc"`
	Tp           string         `xml:"jrnTp"`
	Transactions []xTransaction `xml:"transaction"`
}

type xTransaction struct {
	Nr       string    `xml:"nr"`
	Desc     string    `xml:"desc,omitempty"`
	Period   int       `xml:"periodNumber"`
	Date     string    `xml:"trDt"`
	Amnt     string    `xml:"amnt"`
	AmntTp   string    `xml:"amntTp"`
	SourceID string    `xml:"sourceID,omitempty"`
	Lines    []xTrLine `xml:"trLine"`
}

type xTrLine struct {
	Nr        int    `xml:"nr"`
	AccID     string `xml:"accID"`
	DocRef    string `xml:"docRef"`
	EffDate   string `xml:"effDate"`
	Desc      string `xml:"desc,omitempty"`
	Amnt      string `xml:"amnt"`
	AmntTp    string `xml:"amntTp"`
	CustSupID string `xml:"custSupID,omitempty"`
}

// Journal types of XAF: bank, memorial (general), opening, purchases,
// sales.
const (
	jrnBank     = "B"
	jrnMemorial = "M"
	jrnOpening  = "O"
	jrnPurchase = "P"
	jrnSales    = "S"
)

var journalOrder = []string{jrnOpening, jrnSales, jrnPurchase, jrnBank, jrnMemorial}

var names = map[string]map[string]string{
	"en":    {jrnBank: "Bank", jrnMemorial: "Memorial", jrnOpening: "Opening balance", jrnPurchase: "Purchases", jrnSales: "Sales", "opening": "Opening balance"},
	"nl":    {jrnBank: "Bank", jrnMemorial: "Memoriaal", jrnOpening: "Beginbalans", jrnPurchase: "Inkoop", jrnSales: "Verkoop", "opening": "Beginbalans"},
	"pt-BR": {jrnBank: "Banco", jrnMemorial: "Diário geral", jrnOpening: "Saldo de abertura", jrnPurchase: "Compras", jrnSales: "Vendas", "opening": "Saldo de abertura"},
}

func label(lang, key string) string {
	if n, ok := names[lang]; ok {
		return n[key]
	}
	return names["en"][key]
}

// journalOf is the journal an entry belongs to by where it comes from.
func journalOf(e journal.Entry) string {
	switch e.Kind {
	case journal.KindOpening:
		return jrnOpening
	case journal.KindAuto:
		if e.Source != nil {
			switch e.Source.Type {
			case "sales_invoice":
				return jrnSales
			case "incoming_document":
				return jrnPurchase
			case "bank_transaction":
				return jrnBank
			}
		}
	}
	return jrnMemorial
}

const day = "2006-01-02"

// amount is a minor-unit amount as XAF writes it: positive, two
// decimals, with D(ebit) or C(redit).
func amount(minor int64) (string, string) {
	tp := "D"
	if minor < 0 {
		minor, tp = -minor, "C"
	}
	return fmt.Sprintf("%d.%02d", minor/100, minor%100), tp
}

func money(minor int64) string {
	s, _ := amount(minor)
	return s
}

// Write writes in as XAF 3.2.
func Write(w io.Writer, in Input) error {
	codes := map[string]string{}
	f := xFile{Xmlns: Namespace,
		Header: xHeader{FiscalYear: in.Year.End.Format("2006"), StartDate: in.Year.Start.Format(day), EndDate: in.Year.End.Format(day),
			CurCode: in.Currency, DateCreated: in.Created.Format(day), SoftwareDesc: in.Software, SoftwareVersion: in.Version},
		Company: xCompany{CompanyIdent: in.Company.Ident, CompanyName: in.Company.Name, TaxRegistrationCountry: in.Company.TaxCountry,
			TaxRegIdent: in.Company.TaxRegIdent},
	}
	if a := in.Company.Address; a != (Address{}) {
		f.Company.StreetAddress = &xAddress{Streetname: a.Street, Number: a.Number, City: a.City, PostalCode: a.PostalCode, Country: a.Country}
	}
	if len(in.Parties) > 0 {
		cs := &xCustSups{}
		for _, p := range in.Parties {
			tp := "O"
			switch {
			case p.Customer && p.Supplier:
				tp = "B"
			case p.Customer:
				tp = "C"
			case p.Supplier:
				tp = "S"
			}
			cs.List = append(cs.List, xCustSup{ID: p.ID, Name: p.Name, Tp: tp, TaxRegIdent: p.TaxRegIdent, Country: p.Country})
		}
		f.Company.CustomersSuppliers = cs
	}
	for _, a := range in.Accounts {
		codes[a.ID] = a.Code
		tp := "B"
		if a.Type.ProfitAndLoss() {
			tp = "P"
		}
		f.Company.GeneralLedger.Accounts = append(f.Company.GeneralLedger.Accounts, xAccount{ID: a.Code, Desc: a.Name, Tp: tp})
	}
	vatIDs := map[string]string{}
	if len(in.VATCodes) > 0 {
		vc := &xVatCodes{}
		for _, c := range in.VATCodes {
			id := c.Key
			if id == "" {
				id = c.ID
			}
			vatIDs[c.ID] = id
			vc.List = append(vc.List, xVatCode{ID: id, Desc: c.Name})
		}
		f.Company.VatCodes = vc
	}
	months := monthsOf(in.Year)
	for i, m := range months {
		f.Company.Periods.List = append(f.Company.Periods.List, xPeriod{Nr: i + 1, Desc: m.start.Format("2006-01"),
			Start: m.start.Format(day), End: m.end.Format(day)})
	}
	if len(in.Opening) > 0 {
		ob := &xOpening{Date: in.Year.Start.Format(day), Desc: label(in.Language, "opening")}
		var debit, credit int64
		for i, l := range in.Opening {
			code, ok := codes[l.AccountID]
			if !ok {
				return fmt.Errorf("%w: %s", ErrUnknownAccount, l.AccountID)
			}
			amt, tp := amount(l.AmountMinor)
			if l.AmountMinor > 0 {
				debit += l.AmountMinor
			} else {
				credit -= l.AmountMinor
			}
			ob.Lines = append(ob.Lines, xObLine{Nr: i + 1, AccID: code, Amnt: amt, AmntTp: tp})
		}
		if debit != credit {
			return fmt.Errorf("%w: opening balance", ErrUnbalanced)
		}
		ob.LinesCount, ob.TotalDebit, ob.TotalCredit = len(ob.Lines), money(debit), money(credit)
		f.Company.OpeningBalance = ob
	}
	if len(in.Entries) > 0 {
		tr, err := transactions(in, codes, months)
		if err != nil {
			return err
		}
		f.Company.Transactions = tr
	}
	if _, err := io.WriteString(w, xml.Header); err != nil {
		return err
	}
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	if err := enc.Encode(f); err != nil {
		return err
	}
	_, err := io.WriteString(w, "\n")
	return err
}

type month struct{ start, end time.Time }

// monthsOf splits the year into calendar months, the first and last cut
// to the year.
func monthsOf(y periods.Year) []month {
	var out []month
	for s := y.Start; !s.After(y.End); {
		next := time.Date(s.Year(), s.Month()+1, 1, 0, 0, 0, 0, time.UTC)
		e := next.AddDate(0, 0, -1)
		if e.After(y.End) {
			e = y.End
		}
		out = append(out, month{s, e})
		s = next
	}
	return out
}

func periodOf(months []month, t time.Time) int {
	for i, m := range months {
		if !t.Before(m.start) && !t.After(m.end) {
			return i + 1
		}
	}
	return 0
}

// transactions groups the entries by journal; a reversal goes in the
// journal of the entry it reverses, when that is in the year.
func transactions(in Input, codes map[string]string, months []month) (*xTransactions, error) {
	byID := map[string]journal.Entry{}
	for _, e := range in.Entries {
		byID[e.ID] = e
	}
	journals := map[string]*xJournal{}
	tr := &xTransactions{}
	var debit, credit int64
	for _, e := range in.Entries {
		jt := journalOf(e)
		if e.Kind == journal.KindReversal {
			if orig, ok := byID[e.ReversesID]; ok {
				jt = journalOf(orig)
			}
		}
		j, ok := journals[jt]
		if !ok {
			j = &xJournal{ID: jt, Desc: label(in.Language, jt), Tp: jt}
			journals[jt] = j
		}
		x := xTransaction{Nr: fmt.Sprintf("%d", len(j.Transactions)+1), Desc: e.Description, Period: periodOf(months, e.Date),
			Date: e.Date.Format(day), AmntTp: "D", SourceID: e.ID}
		var sum, dr int64
		docRef := e.ID
		if e.Source != nil {
			docRef = e.Source.Type + ":" + e.Source.ID
		}
		for i, l := range e.Lines {
			code, ok := codes[l.AccountID]
			if !ok {
				return nil, fmt.Errorf("%w: %s", ErrUnknownAccount, l.AccountID)
			}
			amt, tp := amount(l.AmountMinor)
			line := xTrLine{Nr: i + 1, AccID: code, DocRef: docRef, EffDate: e.Date.Format(day), Desc: l.Description, Amnt: amt, AmntTp: tp}
			switch {
			case l.CustomerID != nil:
				line.CustSupID = *l.CustomerID
			case l.SupplierID != nil:
				line.CustSupID = *l.SupplierID
			}
			x.Lines = append(x.Lines, line)
			sum += l.AmountMinor
			if l.AmountMinor > 0 {
				dr += l.AmountMinor
			}
		}
		if sum != 0 {
			return nil, fmt.Errorf("%w: entry %s", ErrUnbalanced, e.ID)
		}
		x.Amnt = money(dr)
		j.Transactions = append(j.Transactions, x)
		tr.LinesCount += len(x.Lines)
		debit, credit = debit+dr, credit+dr
	}
	for _, jt := range journalOrder {
		if j, ok := journals[jt]; ok {
			tr.Journals = append(tr.Journals, *j)
		}
	}
	tr.TotalDebit, tr.TotalCredit = money(debit), money(credit)
	return tr, nil
}
