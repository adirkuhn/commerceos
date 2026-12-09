package banking_test

import (
	"errors"
	"testing"
	"time"

	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/sepa"
)

var batchToday = time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)

func payingAccount() banking.Account {
	return banking.Account{ID: "acc-1", TenantID: "t-1", Name: "Main", Kind: banking.KindBank, IBAN: "NL91ABNA0417164300", Currency: "EUR", Active: true}
}

func payee(id string, open int64) banking.Payee {
	return banking.Payee{DocumentID: id, Reference: "INV-" + id, SupplierName: "Beispiel GmbH", IBAN: "NL20INGB0001234567", OpenMinor: open, Currency: "EUR", Payable: true}
}

func batchInput(items ...banking.BatchItemInput) banking.BatchInput {
	return banking.BatchInput{AccountID: "acc-1", ExecutionDate: batchToday.AddDate(0, 0, 1), Items: items}
}

func TestNewBatch_DefaultsToTheOpenBalance(t *testing.T) {
	payees := map[string]banking.Payee{"d1": payee("d1", 12100), "d2": payee("d2", 5000)}
	b, problems, err := banking.NewBatch("t-1", payingAccount(), batchInput(
		banking.BatchItemInput{DocumentID: "d1"}, banking.BatchItemInput{DocumentID: "d2", AmountMinor: 2000}), payees, batchToday)
	if err != nil || len(problems) > 0 {
		t.Fatalf("NewBatch() = %v, %v", problems, err)
	}
	if len(b.Items) != 2 || b.Items[0].AmountMinor != 12100 || b.Items[1].AmountMinor != 2000 {
		t.Fatalf("items = %+v", b.Items)
	}
	if b.Total() != 14100 || b.Status() != banking.BatchDraft {
		t.Errorf("total %d status %s", b.Total(), b.Status())
	}
	it := b.Items[0]
	if it.CreditorName != "Beispiel GmbH" || it.CreditorIBAN != "NL20INGB0001234567" || it.Remittance != "INV-d1" || it.CreditorReference != "" {
		t.Errorf("item snapshot = %+v", it)
	}
}

func TestNewBatch_RFReferenceIsStructured(t *testing.T) {
	p := payee("d1", 100)
	p.Reference = "rf18 5390 0754 7034"
	b, _, err := banking.NewBatch("t-1", payingAccount(), batchInput(banking.BatchItemInput{DocumentID: "d1"}), map[string]banking.Payee{"d1": p}, batchToday)
	if err != nil {
		t.Fatal(err)
	}
	if b.Items[0].CreditorReference != "RF18539007547034" || b.Items[0].Remittance != "" {
		t.Errorf("item = %+v", b.Items[0])
	}
}

func TestNewBatch_ProblemsPerItem(t *testing.T) {
	noIBAN := payee("a", 100)
	noIBAN.IBAN = ""
	badIBAN := payee("b", 100)
	badIBAN.IBAN = "NL00XXXX"
	noName := payee("c", 100)
	noName.SupplierName = " "
	notPayable := payee("d", 100)
	notPayable.Payable = false
	inBatch := payee("e", 100)
	inBatch.InOpenBatch = true
	dollars := payee("f", 100)
	dollars.Currency = "USD"
	payees := map[string]banking.Payee{"a": noIBAN, "b": badIBAN, "c": noName, "d": notPayable, "e": inBatch, "f": dollars, "g": payee("g", 100)}
	_, problems, err := banking.NewBatch("t-1", payingAccount(), batchInput(
		banking.BatchItemInput{DocumentID: "a"}, banking.BatchItemInput{DocumentID: "b"}, banking.BatchItemInput{DocumentID: "c"},
		banking.BatchItemInput{DocumentID: "d"}, banking.BatchItemInput{DocumentID: "e"}, banking.BatchItemInput{DocumentID: "f"},
		banking.BatchItemInput{DocumentID: "g", AmountMinor: 101}, banking.BatchItemInput{DocumentID: "missing"}), payees, batchToday)
	if !errors.Is(err, banking.ErrBatchItemsInvalid) {
		t.Fatalf("err = %v", err)
	}
	want := map[string]error{"a": banking.ErrBatchSupplierIBAN, "b": banking.ErrBatchSupplierIBAN, "c": banking.ErrBatchSupplierName,
		"d": banking.ErrBatchNotPayable, "e": banking.ErrBatchInOtherBatch, "f": banking.ErrBatchCurrency, "g": banking.ErrBatchAmount,
		"missing": banking.ErrBatchNotPayable}
	if len(problems) != len(want) {
		t.Fatalf("problems = %+v", problems)
	}
	for _, p := range problems {
		if !errors.Is(p.Err, want[p.DocumentID]) {
			t.Errorf("%s: %v, want %v", p.DocumentID, p.Err, want[p.DocumentID])
		}
	}
}

func TestNewBatch_Refused(t *testing.T) {
	payees := map[string]banking.Payee{"d1": payee("d1", 100)}
	one := banking.BatchItemInput{DocumentID: "d1"}
	cash := payingAccount()
	cash.Kind, cash.IBAN = banking.KindCash, ""
	inactive := payingAccount()
	inactive.Active = false
	usd := payingAccount()
	usd.Currency = "USD"
	past := batchInput(one)
	past.ExecutionDate = batchToday.AddDate(0, 0, -1)
	cases := []struct {
		name string
		acc  banking.Account
		in   banking.BatchInput
		want error
	}{
		{"cash account", cash, batchInput(one), banking.ErrBatchAccount},
		{"inactive", inactive, batchInput(one), banking.ErrBatchAccount},
		{"not euro", usd, batchInput(one), banking.ErrBatchAccount},
		{"in the past", payingAccount(), past, banking.ErrBatchDate},
		{"no items", payingAccount(), batchInput(), banking.ErrBatchEmpty},
		{"twice", payingAccount(), batchInput(one, one), banking.ErrBatchDuplicate},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := banking.NewBatch("t-1", tc.acc, tc.in, payees, batchToday); !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestBatch_StatusAndOpenItems(t *testing.T) {
	at := batchToday
	b := banking.PaymentBatch{Items: []banking.BatchItem{{ID: "i1", AmountMinor: 100}, {ID: "i2", AmountMinor: 50, PaidMinor: 50}}}
	if b.Status() != banking.BatchDraft {
		t.Errorf("status = %s", b.Status())
	}
	b.ExportedAt = &at
	if b.Status() != banking.BatchExported || b.OpenMinor() != 100 || len(b.OpenItems()) != 1 {
		t.Errorf("status %s open %d", b.Status(), b.OpenMinor())
	}
	b.Items[0].PaidMinor = 100
	if b.Status() != banking.BatchDone || b.OpenMinor() != 0 {
		t.Errorf("status = %s", b.Status())
	}
	if err := b.CanDelete(); !errors.Is(err, banking.ErrBatchPaid) {
		t.Errorf("CanDelete() = %v", err)
	}
	b.Items[0].PaidMinor, b.Items[1].PaidMinor = 0, 0
	if err := b.CanDelete(); err != nil {
		t.Errorf("CanDelete() = %v", err)
	}
}

func TestBatch_SEPAFileParsesBack(t *testing.T) {
	payees := map[string]banking.Payee{"d1": payee("d1", 12100), "d2": payee("d2", 5050)}
	p := payees["d2"]
	p.Reference, p.BIC = "RF18539007547034", "INGBNL2A"
	payees["d2"] = p
	b, _, err := banking.NewBatch("t-1", payingAccount(), batchInput(banking.BatchItemInput{DocumentID: "d1"}, banking.BatchItemInput{DocumentID: "d2"}), payees, batchToday)
	if err != nil {
		t.Fatal(err)
	}
	b.ID, b.Items[0].ID, b.Items[1].ID = "0b3c2a9e-1111-4222-8333-444455556666", "aaaaaaaa-0000-4000-8000-000000000001", "aaaaaaaa-0000-4000-8000-000000000002"
	raw, err := sepa.Write(b.SEPA("Example Shop B.V.", payingAccount(), batchToday))
	if err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	got, err := sepa.Parse(raw)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if got.MessageID != b.MessageID() || len(got.MessageID) > 35 {
		t.Errorf("message id = %q", got.MessageID)
	}
	pb := got.Batches[0]
	if pb.DebtorIBAN != "NL91ABNA0417164300" || pb.DebtorName != "Example Shop B.V." || !pb.ExecutionDate.Equal(b.ExecutionDate) || pb.Total() != 17150 {
		t.Errorf("batch = %+v", pb)
	}
	if tx := pb.Transactions[0]; tx.Remittance != "INV-d1" || tx.CreditorIBAN != "NL20INGB0001234567" || tx.EndToEndID != b.Items[0].EndToEndID() {
		t.Errorf("first transfer = %+v", tx)
	}
	if tx := pb.Transactions[1]; tx.CreditorReference != "RF18539007547034" || tx.CreditorBIC != "INGBNL2A" {
		t.Errorf("second transfer = %+v", tx)
	}
}

func TestSuggestBatches(t *testing.T) {
	at := batchToday
	exported := banking.PaymentBatch{ID: "b1", ExecutionDate: batchToday, ExportedAt: &at,
		Items: []banking.BatchItem{{AmountMinor: 100}, {AmountMinor: 50}, {AmountMinor: 25, PaidMinor: 25}}}
	draft := banking.PaymentBatch{ID: "b2", ExecutionDate: batchToday, Items: []banking.BatchItem{{AmountMinor: 150}}}
	out := banking.Transaction{AmountMinor: -150, BookingDate: batchToday.AddDate(0, 0, 1)}
	got := banking.SuggestBatches(out, []banking.PaymentBatch{exported, draft})
	if len(got) != 1 || got[0].ID != "b1" {
		t.Fatalf("SuggestBatches() = %+v", got)
	}
	if n := banking.SuggestBatches(banking.Transaction{AmountMinor: 150}, []banking.PaymentBatch{exported}); len(n) != 0 {
		t.Errorf("money in got %+v", n)
	}
	if n := banking.SuggestBatches(banking.Transaction{AmountMinor: -149}, []banking.PaymentBatch{exported}); len(n) != 0 {
		t.Errorf("other amount got %+v", n)
	}
}
