// Package sepa reads and writes SEPA credit transfer files (ISO 20022
// pain.001): one file a bank takes to pay many transfers at once, such as
// a run of supplier payments.
package sepa

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/adirkuhn/commerceos/domain/bank"
)

// Namespace is the pain.001 version Write produces.
const Namespace = "urn:iso:std:iso:20022:tech:xsd:pain.001.001.09"

const (
	maxName       = 70
	maxRemittance = 140
	maxID         = 35
	notProvided   = "NOTPROVIDED"
)

var (
	// ErrInvalid reports a file that is not a credit transfer initiation.
	ErrInvalid = errors.New("not a SEPA credit transfer file")
	// Errors Write returns for a transfer a bank would refuse.
	ErrMessageID     = errors.New("a SEPA file needs a message id of 1 to 35 characters")
	ErrEmpty         = errors.New("a SEPA file needs at least one transfer in every batch")
	ErrIBAN          = errors.New("an IBAN in the SEPA file is not valid")
	ErrBIC           = errors.New("a BIC in the SEPA file is not valid")
	ErrName          = errors.New("every account in a SEPA file needs a holder's name")
	ErrExecutionDate = errors.New("a SEPA batch needs the day it is to be paid")
	ErrAmount        = errors.New("a SEPA transfer's amount must be more than zero")
	ErrCurrency      = errors.New("a SEPA transfer is in euros")
	ErrReference     = errors.New("a structured creditor reference in a SEPA file is a valid RF reference")
)

// Transfer is a credit transfer initiation: batches of payments from the
// accounts of one initiator.
type Transfer struct {
	MessageID     string
	Created       time.Time
	InitiatorName string
	Batches       []Batch
}

// Batch is a payment information block: transfers from one account on one
// day.
type Batch struct {
	// ID is optional; Write numbers batches after the message id.
	ID            string
	ExecutionDate time.Time
	DebtorName    string
	DebtorIBAN    string
	// DebtorBIC is optional.
	DebtorBIC string
	// Country is optional; Write takes it from the IBAN.
	Country      string
	Transactions []Transaction
}

// Transaction is one transfer to a creditor.
type Transaction struct {
	InstructionID string
	EndToEndID    string
	// AmountMinor is positive, in cents.
	AmountMinor  int64
	Currency     string
	CreditorName string
	CreditorIBAN string
	CreditorBIC  string
	// Remittance is the unstructured message, such as an invoice number.
	Remittance string
	// CreditorReference is a structured ISO 11649 (RF) reference; when
	// set it is sent instead of Remittance.
	CreditorReference string
}

// Total is what the batch transfers, in cents.
func (b Batch) Total() int64 {
	var sum int64
	for _, t := range b.Transactions {
		sum += t.AmountMinor
	}
	return sum
}

// Write renders the transfer as pain.001.001.09, after checking what a
// bank would refuse. IBANs and BICs may carry spaces or lower case; names
// and messages longer than the format allows are cut.
func Write(t Transfer) ([]byte, error) {
	t.MessageID = strings.TrimSpace(t.MessageID)
	if t.MessageID == "" || utf8.RuneCountInString(t.MessageID) > maxID {
		return nil, ErrMessageID
	}
	if len(t.Batches) == 0 {
		return nil, ErrEmpty
	}
	var count int
	var sum int64
	doc := document{XMLNS: Namespace, XSI: "http://www.w3.org/2001/XMLSchema-instance"}
	for i, batch := range t.Batches {
		p, err := writeBatch(t.MessageID, i, batch)
		if err != nil {
			return nil, fmt.Errorf("batch %d: %w", i+1, err)
		}
		count += len(batch.Transactions)
		sum += batch.Total()
		doc.Initiation.Payments = append(doc.Initiation.Payments, p)
	}
	doc.Initiation.Header = header{
		MessageID: t.MessageID, Created: t.Created.UTC().Format(time.RFC3339), Count: count, Sum: decimal(sum),
		Initiator: party{Name: cut(t.InitiatorName, maxName)},
	}
	var b bytes.Buffer
	b.WriteString(xml.Header)
	enc := xml.NewEncoder(&b)
	enc.Indent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	b.WriteString("\n")
	return b.Bytes(), nil
}

func writeBatch(messageID string, i int, batch Batch) (paymentInfo, error) {
	iban, bic, err := account(batch.DebtorIBAN, batch.DebtorBIC)
	if err != nil {
		return paymentInfo{}, err
	}
	switch {
	case strings.TrimSpace(batch.DebtorName) == "":
		return paymentInfo{}, ErrName
	case batch.ExecutionDate.IsZero():
		return paymentInfo{}, ErrExecutionDate
	case len(batch.Transactions) == 0:
		return paymentInfo{}, ErrEmpty
	}
	country := firstOf(strings.ToUpper(strings.TrimSpace(batch.Country)), iban[:2])
	p := paymentInfo{
		ID: firstOf(strings.TrimSpace(batch.ID), fmt.Sprintf("%s-%d", messageID, i+1)), Method: "TRF", BatchBooking: "true",
		Count: len(batch.Transactions), Sum: decimal(batch.Total()),
		TypeInfo:      &typeInfo{ServiceLevel: code{Code: "SEPA"}},
		ExecutionDate: &dateChoice{Date: batch.ExecutionDate.Format(time.DateOnly)},
		Debtor:        party{Name: cut(batch.DebtorName, maxName), Country: country},
		DebtorAccount: accountRef{ID: accountID{IBAN: iban}},
		DebtorAgent:   agent{Institution: institution{BICFI: bic}},
	}
	if bic == "" {
		p.DebtorAgent.Institution.Other = &other{ID: notProvided}
	}
	for j, tx := range batch.Transactions {
		out, err := writeTransaction(tx)
		if err != nil {
			return paymentInfo{}, fmt.Errorf("transfer %d: %w", j+1, err)
		}
		p.Transactions = append(p.Transactions, out)
	}
	return p, nil
}

func writeTransaction(tx Transaction) (creditTransfer, error) {
	iban, bic, err := account(tx.CreditorIBAN, tx.CreditorBIC)
	if err != nil {
		return creditTransfer{}, err
	}
	currency := firstOf(strings.ToUpper(strings.TrimSpace(tx.Currency)), "EUR")
	switch {
	case strings.TrimSpace(tx.CreditorName) == "":
		return creditTransfer{}, ErrName
	case tx.AmountMinor <= 0:
		return creditTransfer{}, ErrAmount
	case currency != "EUR":
		return creditTransfer{}, ErrCurrency
	}
	out := creditTransfer{
		PaymentID:       paymentID{InstructionID: cut(tx.InstructionID, maxID), EndToEndID: firstOf(cut(tx.EndToEndID, maxID), notProvided)},
		Amount:          amount{Instructed: instructed{Currency: currency, Value: decimal(tx.AmountMinor)}},
		Creditor:        party{Name: cut(tx.CreditorName, maxName)},
		CreditorAccount: accountRef{ID: accountID{IBAN: iban}},
	}
	if bic != "" {
		out.CreditorAgent = &agent{Institution: institution{BICFI: bic}}
	}
	if ref := strings.ToUpper(strings.ReplaceAll(tx.CreditorReference, " ", "")); ref != "" {
		if !validRF(ref) {
			return creditTransfer{}, ErrReference
		}
		out.Remittance = &remittance{Structured: &structured{Reference: creditorRef{
			Type: refType{Code: code{Code: "SCOR"}, Issuer: "ISO"}, Reference: ref}}}
	} else if r := cut(tx.Remittance, maxRemittance); r != "" {
		out.Remittance = &remittance{Unstructured: r}
	}
	return out, nil
}

// account normalises and checks an IBAN and an optional BIC.
func account(rawIBAN, rawBIC string) (iban, bic string, err error) {
	iban = bank.NormalizeIBAN(rawIBAN)
	if !bank.ValidIBAN(iban) {
		return "", "", ErrIBAN
	}
	bic = bank.NormalizeBIC(rawBIC)
	if bic != "" && !bank.ValidBIC(bic) {
		return "", "", ErrBIC
	}
	return iban, bic, nil
}

// Parse reads a credit transfer initiation of any pain.001.001 version,
// such as .03 or .09.
func Parse(data []byte) (Transfer, error) {
	var doc document
	if err := xml.Unmarshal(data, &doc); err != nil {
		return Transfer{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if doc.XMLName.Local != "Document" || !strings.Contains(doc.XMLName.Space, "pain.001.001") || len(doc.Initiation.Payments) == 0 {
		return Transfer{}, ErrInvalid
	}
	h := doc.Initiation.Header
	t := Transfer{MessageID: strings.TrimSpace(h.MessageID), InitiatorName: strings.TrimSpace(h.Initiator.Name)}
	created := strings.TrimSpace(h.Created)
	if c, err := time.Parse("2006-01-02T15:04:05", created[:min(19, len(created))]); err == nil {
		t.Created = c
	}
	for i, p := range doc.Initiation.Payments {
		b, err := parseBatch(p)
		if err != nil {
			return Transfer{}, fmt.Errorf("%w: payment information %d %s", ErrInvalid, i+1, err.Error())
		}
		t.Batches = append(t.Batches, b)
	}
	return t, nil
}

func parseBatch(p paymentInfo) (Batch, error) {
	day := ""
	if p.ExecutionDate != nil {
		day = firstOf(strings.TrimSpace(p.ExecutionDate.Date), strings.TrimSpace(p.ExecutionDate.Text))
	}
	when, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return Batch{}, errors.New("has no requested execution date")
	}
	b := Batch{
		ID: strings.TrimSpace(p.ID), ExecutionDate: when, DebtorName: strings.TrimSpace(p.Debtor.Name), Country: strings.TrimSpace(p.Debtor.Country),
		DebtorIBAN: bank.NormalizeIBAN(p.DebtorAccount.ID.IBAN),
		DebtorBIC:  bank.NormalizeBIC(firstOf(p.DebtorAgent.Institution.BICFI, p.DebtorAgent.Institution.BIC)),
	}
	for j, tx := range p.Transactions {
		a, err := parseDecimal(tx.Amount.Instructed.Value)
		if err != nil || a <= 0 {
			return Batch{}, fmt.Errorf("transaction %d has no positive amount", j+1)
		}
		out := Transaction{
			InstructionID: strings.TrimSpace(tx.PaymentID.InstructionID), EndToEndID: strings.TrimSpace(tx.PaymentID.EndToEndID), AmountMinor: a,
			Currency: strings.TrimSpace(tx.Amount.Instructed.Currency), CreditorName: strings.TrimSpace(tx.Creditor.Name),
			CreditorIBAN: bank.NormalizeIBAN(tx.CreditorAccount.ID.IBAN),
		}
		if tx.CreditorAgent != nil {
			out.CreditorBIC = bank.NormalizeBIC(firstOf(tx.CreditorAgent.Institution.BICFI, tx.CreditorAgent.Institution.BIC))
		}
		if tx.Remittance != nil {
			out.Remittance = strings.TrimSpace(tx.Remittance.Unstructured)
			if s := tx.Remittance.Structured; s != nil {
				out.CreditorReference = strings.TrimSpace(s.Reference.Reference)
			}
		}
		if out.EndToEndID == notProvided {
			out.EndToEndID = ""
		}
		if out.CreditorIBAN == "" {
			return Batch{}, fmt.Errorf("transaction %d has no creditor IBAN", j+1)
		}
		b.Transactions = append(b.Transactions, out)
	}
	if len(b.Transactions) == 0 {
		return Batch{}, errors.New("has no transactions")
	}
	return b, nil
}

// decimal writes cents as "121.00".
func decimal(minor int64) string {
	sign := ""
	if minor < 0 {
		sign, minor = "-", -minor
	}
	return fmt.Sprintf("%s%d.%02d", sign, minor/100, minor%100)
}

// parseDecimal reads "121", "121.5" or "121.00" as cents.
func parseDecimal(s string) (int64, error) {
	s = strings.TrimSpace(s)
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" || len(frac) > 2 || strings.ContainsAny(whole+frac, "+-") {
		return 0, ErrInvalid
	}
	frac += strings.Repeat("0", 2-len(frac))
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w > 1e15 {
		return 0, ErrInvalid
	}
	f, err := strconv.ParseInt(frac, 10, 64)
	if err != nil {
		return 0, ErrInvalid
	}
	return w*100 + f, nil
}

// cut trims s and keeps at most n characters.
func cut(s string, n int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:n]))
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

type document struct {
	XMLName    xml.Name   `xml:"Document"`
	XMLNS      string     `xml:"xmlns,attr,omitempty"`
	XSI        string     `xml:"xmlns:xsi,attr,omitempty"`
	Initiation initiation `xml:"CstmrCdtTrfInitn"`
}

type initiation struct {
	Header   header        `xml:"GrpHdr"`
	Payments []paymentInfo `xml:"PmtInf"`
}

type header struct {
	MessageID string `xml:"MsgId"`
	Created   string `xml:"CreDtTm"`
	Count     int    `xml:"NbOfTxs"`
	Sum       string `xml:"CtrlSum"`
	Initiator party  `xml:"InitgPty"`
}

type party struct {
	Name    string `xml:"Nm"`
	Country string `xml:"CtryOfRes,omitempty"`
}

type paymentInfo struct {
	ID            string           `xml:"PmtInfId"`
	Method        string           `xml:"PmtMtd"`
	BatchBooking  string           `xml:"BtchBookg,omitempty"`
	Count         int              `xml:"NbOfTxs"`
	Sum           string           `xml:"CtrlSum"`
	TypeInfo      *typeInfo        `xml:"PmtTpInf,omitempty"`
	ExecutionDate *dateChoice      `xml:"ReqdExctnDt"`
	Debtor        party            `xml:"Dbtr"`
	DebtorAccount accountRef       `xml:"DbtrAcct"`
	DebtorAgent   agent            `xml:"DbtrAgt"`
	Transactions  []creditTransfer `xml:"CdtTrfTxInf"`
}

type typeInfo struct {
	ServiceLevel code `xml:"SvcLvl"`
}

type code struct {
	Code string `xml:"Cd"`
}

// dateChoice is a date: in pain.001.001.03 the element's text, from .09 a
// Dt element inside it.
type dateChoice struct {
	Date string `xml:"Dt,omitempty"`
	Text string `xml:",chardata"`
}

type accountRef struct {
	ID accountID `xml:"Id"`
}

type accountID struct {
	IBAN string `xml:"IBAN"`
}

type agent struct {
	Institution institution `xml:"FinInstnId"`
}

type institution struct {
	BICFI string `xml:"BICFI,omitempty"`
	// BIC is the element pain.001.001.03 uses.
	BIC   string `xml:"BIC,omitempty"`
	Other *other `xml:"Othr,omitempty"`
}

type other struct {
	ID string `xml:"Id"`
}

type creditTransfer struct {
	PaymentID       paymentID   `xml:"PmtId"`
	Amount          amount      `xml:"Amt"`
	CreditorAgent   *agent      `xml:"CdtrAgt,omitempty"`
	Creditor        party       `xml:"Cdtr"`
	CreditorAccount accountRef  `xml:"CdtrAcct"`
	Remittance      *remittance `xml:"RmtInf,omitempty"`
}

type paymentID struct {
	InstructionID string `xml:"InstrId,omitempty"`
	EndToEndID    string `xml:"EndToEndId"`
}

type amount struct {
	Instructed instructed `xml:"InstdAmt"`
}

type instructed struct {
	Currency string `xml:"Ccy,attr"`
	Value    string `xml:",chardata"`
}

type remittance struct {
	Unstructured string      `xml:"Ustrd,omitempty"`
	Structured   *structured `xml:"Strd,omitempty"`
}

type structured struct {
	Reference creditorRef `xml:"CdtrRefInf"`
}

type creditorRef struct {
	Type      refType `xml:"Tp"`
	Reference string  `xml:"Ref"`
}

type refType struct {
	Code   code   `xml:"CdOrPrtry"`
	Issuer string `xml:"Issr,omitempty"`
}

// validRF checks an ISO 11649 reference (upper case, no spaces): RF, two
// check digits and 1 to 21 letters or digits, mod 97 equal to 1.
func validRF(ref string) bool {
	if len(ref) < 5 || len(ref) > 25 || !strings.HasPrefix(ref, "RF") {
		return false
	}
	rem := 0
	for _, r := range ref[4:] + ref[:4] {
		switch {
		case r >= '0' && r <= '9':
			rem = (rem*10 + int(r-'0')) % 97
		case r >= 'A' && r <= 'Z':
			rem = (rem*100 + int(r-'A'+10)) % 97
		default:
			return false
		}
	}
	return rem == 1
}
