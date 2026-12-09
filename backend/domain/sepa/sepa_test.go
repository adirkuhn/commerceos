package sepa_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	gocmp "github.com/google/go-cmp/cmp"

	"github.com/adirkuhn/commerceos/domain/sepa"
)

func sample() sepa.Transfer {
	return sepa.Transfer{
		MessageID: "PAY-1", Created: time.Date(2026, 11, 11, 10, 0, 0, 0, time.UTC), InitiatorName: "Example Shop B.V.",
		Batches: []sepa.Batch{{
			ID: "PAY-1-1", ExecutionDate: time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC), DebtorName: "Example Shop B.V.",
			DebtorIBAN: "NL91ABNA0417164300", DebtorBIC: "ABNANL2A", Country: "NL",
			Transactions: []sepa.Transaction{
				{InstructionID: "1", EndToEndID: "E2E-1", AmountMinor: 12100, Currency: "EUR", CreditorName: "Supplier B.V.", CreditorIBAN: "NL44RABO0123456789", CreditorBIC: "RABONL2U", Remittance: "INV-1"},
				{EndToEndID: "E2E-2", AmountMinor: 5050, Currency: "EUR", CreditorName: "Other B.V.", CreditorIBAN: "NL20INGB0001234567"},
			},
		}},
	}
}

func TestWriteThenParseRoundTrips(t *testing.T) {
	raw, err := sepa.Write(sample())
	if err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	text := string(raw)
	for _, want := range []string{sepa.Namespace, "<NbOfTxs>2</NbOfTxs>", "<CtrlSum>171.50</CtrlSum>", `<InstdAmt Ccy="EUR">121.00</InstdAmt>`, "<Dt>2026-11-12</Dt>", "<BICFI>ABNANL2A</BICFI>", "<Cd>SEPA</Cd>"} {
		if !strings.Contains(text, want) {
			t.Errorf("Write() lacks %q:\n%s", want, text)
		}
	}
	got, err := sepa.Parse(raw)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if diff := gocmp.Diff(sample(), got); diff != "" {
		t.Errorf("round trip diff (-want +got):\n%s", diff)
	}
}

func TestWriteFillsTheDefaults(t *testing.T) {
	tr := sample()
	b := &tr.Batches[0]
	b.ID, b.DebtorBIC, b.Country = "", "", ""
	b.DebtorIBAN = "nl91 abna 0417 1643 00"
	b.Transactions = b.Transactions[1:]
	b.Transactions[0].Currency, b.Transactions[0].EndToEndID = "", ""

	raw, err := sepa.Write(tr)
	if err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	text := string(raw)
	for _, want := range []string{"<PmtInfId>PAY-1-1</PmtInfId>", "<CtryOfRes>NL</CtryOfRes>", "<IBAN>NL91ABNA0417164300</IBAN>", "<Id>NOTPROVIDED</Id>", "<EndToEndId>NOTPROVIDED</EndToEndId>", `Ccy="EUR"`} {
		if !strings.Contains(text, want) {
			t.Errorf("Write() lacks %q:\n%s", want, text)
		}
	}
}

func TestWriteShortensNamesAndMessages(t *testing.T) {
	tr := sample()
	tx := &tr.Batches[0].Transactions[0]
	tx.CreditorName = strings.Repeat("n", 80)
	tx.Remittance = strings.Repeat("r", 150)

	raw, err := sepa.Write(tr)
	if err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	got, err := sepa.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	out := got.Batches[0].Transactions[0]
	if len(out.CreditorName) != 70 || len(out.Remittance) != 140 {
		t.Errorf("name %d, message %d characters; want 70 and 140", len(out.CreditorName), len(out.Remittance))
	}
}

func TestWriteRefuses(t *testing.T) {
	cases := map[string]struct {
		change func(*sepa.Transfer)
		want   error
	}{
		"no message id":     {func(t *sepa.Transfer) { t.MessageID = " " }, sepa.ErrMessageID},
		"long message id":   {func(t *sepa.Transfer) { t.MessageID = strings.Repeat("x", 36) }, sepa.ErrMessageID},
		"no batches":        {func(t *sepa.Transfer) { t.Batches = nil }, sepa.ErrEmpty},
		"no transactions":   {func(t *sepa.Transfer) { t.Batches[0].Transactions = nil }, sepa.ErrEmpty},
		"bad debtor IBAN":   {func(t *sepa.Transfer) { t.Batches[0].DebtorIBAN = "NL00ABNA0417164300" }, sepa.ErrIBAN},
		"bad debtor BIC":    {func(t *sepa.Transfer) { t.Batches[0].DebtorBIC = "X" }, sepa.ErrBIC},
		"no debtor name":    {func(t *sepa.Transfer) { t.Batches[0].DebtorName = "" }, sepa.ErrName},
		"no execution date": {func(t *sepa.Transfer) { t.Batches[0].ExecutionDate = time.Time{} }, sepa.ErrExecutionDate},
		"bad creditor IBAN": {func(t *sepa.Transfer) { t.Batches[0].Transactions[0].CreditorIBAN = "NL44RABO0123456788" }, sepa.ErrIBAN},
		"bad creditor BIC":  {func(t *sepa.Transfer) { t.Batches[0].Transactions[0].CreditorBIC = "12" }, sepa.ErrBIC},
		"no creditor name":  {func(t *sepa.Transfer) { t.Batches[0].Transactions[0].CreditorName = " " }, sepa.ErrName},
		"zero amount":       {func(t *sepa.Transfer) { t.Batches[0].Transactions[0].AmountMinor = 0 }, sepa.ErrAmount},
		"negative amount":   {func(t *sepa.Transfer) { t.Batches[0].Transactions[0].AmountMinor = -1 }, sepa.ErrAmount},
		"other currency":    {func(t *sepa.Transfer) { t.Batches[0].Transactions[0].Currency = "USD" }, sepa.ErrCurrency},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			tr := sample()
			tc.change(&tr)
			if _, err := sepa.Write(tr); !errors.Is(err, tc.want) {
				t.Errorf("Write() error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestParseReadsVersion03(t *testing.T) {
	raw := `<?xml version="1.0" encoding="UTF-8"?>
<Document xmlns="urn:iso:std:iso:20022:tech:xsd:pain.001.001.03">
  <CstmrCdtTrfInitn>
    <GrpHdr><MsgId>OLD-1</MsgId><CreDtTm>2026-11-11T09:00:00</CreDtTm><NbOfTxs>1</NbOfTxs><CtrlSum>10.00</CtrlSum><InitgPty><Nm>Example Shop B.V.</Nm></InitgPty></GrpHdr>
    <PmtInf>
      <PmtInfId>OLD-1-1</PmtInfId><PmtMtd>TRF</PmtMtd><NbOfTxs>1</NbOfTxs><CtrlSum>10.00</CtrlSum>
      <ReqdExctnDt>2026-11-13</ReqdExctnDt>
      <Dbtr><Nm>Example Shop B.V.</Nm></Dbtr>
      <DbtrAcct><Id><IBAN>NL91 ABNA 0417 1643 00</IBAN></Id></DbtrAcct>
      <DbtrAgt><FinInstnId><BIC>ABNANL2A</BIC></FinInstnId></DbtrAgt>
      <CdtTrfTxInf>
        <PmtId><EndToEndId>NOTPROVIDED</EndToEndId></PmtId>
        <Amt><InstdAmt Ccy="EUR">10.00</InstdAmt></Amt>
        <Cdtr><Nm>Supplier B.V.</Nm></Cdtr>
        <CdtrAcct><Id><IBAN>NL44RABO0123456789</IBAN></Id></CdtrAcct>
        <RmtInf><Ustrd>INV-9</Ustrd></RmtInf>
      </CdtTrfTxInf>
    </PmtInf>
  </CstmrCdtTrfInitn>
</Document>`
	got, err := sepa.Parse([]byte(raw))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	b := got.Batches[0]
	if b.DebtorIBAN != "NL91ABNA0417164300" || b.DebtorBIC != "ABNANL2A" || b.ExecutionDate.Format(time.DateOnly) != "2026-11-13" {
		t.Errorf("batch = %+v", b)
	}
	tx := b.Transactions[0]
	if tx.AmountMinor != 1000 || tx.EndToEndID != "" || tx.Remittance != "INV-9" {
		t.Errorf("transaction = %+v", tx)
	}
}

func TestParseRefusesOtherFiles(t *testing.T) {
	for name, raw := range map[string]string{
		"not xml":      "hello",
		"direct debit": `<Document xmlns="urn:iso:std:iso:20022:tech:xsd:pain.008.001.02"><CstmrDrctDbtInitn/></Document>`,
		"no payments":  `<Document xmlns="urn:iso:std:iso:20022:tech:xsd:pain.001.001.09"><CstmrCdtTrfInitn><GrpHdr><MsgId>x</MsgId></GrpHdr></CstmrCdtTrfInitn></Document>`,
		"bad amount":   `<Document xmlns="urn:iso:std:iso:20022:tech:xsd:pain.001.001.09"><CstmrCdtTrfInitn><PmtInf><ReqdExctnDt><Dt>2026-01-01</Dt></ReqdExctnDt><CdtTrfTxInf><Amt><InstdAmt Ccy="EUR">x</InstdAmt></Amt></CdtTrfTxInf></PmtInf></CstmrCdtTrfInitn></Document>`,
		"three places": `<Document xmlns="urn:iso:std:iso:20022:tech:xsd:pain.001.001.09"><CstmrCdtTrfInitn><PmtInf><ReqdExctnDt><Dt>2026-01-01</Dt></ReqdExctnDt><CdtTrfTxInf><Amt><InstdAmt Ccy="EUR">1.001</InstdAmt></Amt></CdtTrfTxInf></PmtInf></CstmrCdtTrfInitn></Document>`,
		"no execution": `<Document xmlns="urn:iso:std:iso:20022:tech:xsd:pain.001.001.09"><CstmrCdtTrfInitn><PmtInf></PmtInf></CstmrCdtTrfInitn></Document>`,
		"no creditor":  `<Document xmlns="urn:iso:std:iso:20022:tech:xsd:pain.001.001.09"><CstmrCdtTrfInitn><PmtInf><ReqdExctnDt><Dt>2026-01-01</Dt></ReqdExctnDt><CdtTrfTxInf><Amt><InstdAmt Ccy="EUR">1.00</InstdAmt></Amt></CdtTrfTxInf></PmtInf></CstmrCdtTrfInitn></Document>`,
		"no transfers": `<Document xmlns="urn:iso:std:iso:20022:tech:xsd:pain.001.001.09"><CstmrCdtTrfInitn><PmtInf><ReqdExctnDt><Dt>2026-01-01</Dt></ReqdExctnDt></PmtInf></CstmrCdtTrfInitn></Document>`,
	} {
		if _, err := sepa.Parse([]byte(raw)); !errors.Is(err, sepa.ErrInvalid) {
			t.Errorf("%s: Parse() error = %v, want ErrInvalid", name, err)
		}
	}
}

func TestBatchTotal(t *testing.T) {
	if got := sample().Batches[0].Total(); got != 17150 {
		t.Errorf("Total() = %d, want 17150", got)
	}
}

func TestWriteStructuredReference(t *testing.T) {
	tr := sample()
	tr.Batches[0].Transactions[0].Remittance = ""
	tr.Batches[0].Transactions[0].CreditorReference = "RF18 5390 0754 7034"
	raw, err := sepa.Write(tr)
	if err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	text := string(raw)
	for _, want := range []string{"<Strd>", "<Cd>SCOR</Cd>", "<Issr>ISO</Issr>", "<Ref>RF18539007547034</Ref>"} {
		if !strings.Contains(text, want) {
			t.Errorf("Write() lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "<Ustrd>") {
		t.Errorf("a structured reference leaves out the message:\n%s", text)
	}
	got, err := sepa.Parse(raw)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if ref := got.Batches[0].Transactions[0].CreditorReference; ref != "RF18539007547034" {
		t.Errorf("parsed reference = %q", ref)
	}
}

func TestWriteRefusesAnInvalidStructuredReference(t *testing.T) {
	tr := sample()
	tr.Batches[0].Transactions[0].CreditorReference = "RF00 1234"
	if _, err := sepa.Write(tr); !errors.Is(err, sepa.ErrReference) {
		t.Errorf("Write() error = %v, want ErrReference", err)
	}
}
