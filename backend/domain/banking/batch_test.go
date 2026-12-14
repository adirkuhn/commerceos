package banking_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/adirkuhn/commerceos/domain/bankfeed"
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

func revolutInput(items ...banking.BatchItemInput) banking.BatchInput {
	in := batchInput(items...)
	in.Method = banking.MethodRevolut
	return in
}

func TestNewBatch_RevolutDraftNeedsNoIBANOnTheAccount(t *testing.T) {
	a := payingAccount()
	a.IBAN = ""
	_, _, err := banking.NewBatch("t-1", a, batchInput(banking.BatchItemInput{DocumentID: "d1"}), map[string]banking.Payee{"d1": payee("d1", 100)}, batchToday)
	if !errors.Is(err, banking.ErrBatchAccount) {
		t.Fatalf("a SEPA file needs the account's IBAN: %v", err)
	}

	b, _, err := banking.NewBatch("t-1", a, revolutInput(banking.BatchItemInput{DocumentID: "d1"}), map[string]banking.Payee{"d1": payee("d1", 100)}, batchToday)
	if err != nil || b.Method != banking.MethodRevolut {
		t.Fatalf("NewBatch() = %+v, %v", b, err)
	}
	a.Currency = "USD"
	if _, _, err := banking.NewBatch("t-1", a, revolutInput(banking.BatchItemInput{DocumentID: "d1"}), map[string]banking.Payee{"d1": payee("d1", 100)}, batchToday); !errors.Is(err, banking.ErrBatchRevolutAccount) {
		t.Errorf("a dollar account = %v", err)
	}
}

func TestPaymentBatch_RevolutDraft(t *testing.T) {
	rf, long := payee("d2", 2500), payee("d3", 99)
	rf.Reference = "RF18 5390 0754 7034"
	long.Reference = strings.Repeat("x", 200)
	b, _, err := banking.NewBatch("t-1", payingAccount(), revolutInput(
		banking.BatchItemInput{DocumentID: "d1", AmountMinor: 1000}, banking.BatchItemInput{DocumentID: "d2"}, banking.BatchItemInput{DocumentID: "d3"}),
		map[string]banking.Payee{"d1": payee("d1", 12100), "d2": rf, "d3": long}, batchToday)
	if err != nil {
		t.Fatal(err)
	}
	b.ID = "0b1f6c1e-2f0a-4c55-9a7e-3d1c2b4a5e6f"

	d := b.RevolutDraft("rev-acc-1")

	if d.Title != "CommerceOS CO0b1f6c1e2f0a4c559a7e3d1c2b4a5e6f" || d.AccountID != "rev-acc-1" || !d.Date.Equal(batchToday.AddDate(0, 0, 1)) {
		t.Errorf("draft = %+v", d)
	}
	want := []bankfeed.DraftPayment{
		{Name: "Beispiel GmbH", IBAN: "NL20INGB0001234567", AmountMinor: 1000, Currency: "EUR", Reference: "INV-d1"},
		{Name: "Beispiel GmbH", IBAN: "NL20INGB0001234567", AmountMinor: 2500, Currency: "EUR", Reference: "RF18539007547034"},
		{Name: "Beispiel GmbH", IBAN: "NL20INGB0001234567", AmountMinor: 99, Currency: "EUR", Reference: strings.Repeat("x", 140)},
	}
	if !reflect.DeepEqual(d.Payments, want) {
		t.Errorf("payments = %+v", d.Payments)
	}
}

func TestPaymentBatch_SentToRevolut(t *testing.T) {
	b, _, _ := banking.NewBatch("t-1", payingAccount(), revolutInput(banking.BatchItemInput{DocumentID: "d1"}), map[string]banking.Payee{"d1": payee("d1", 100)}, batchToday)
	if err := b.CanExport(); !errors.Is(err, banking.ErrBatchRevolutDraft) {
		t.Errorf("CanExport() = %v, a draft has no file", err)
	}
	if err := b.CanSendToRevolut(); err != nil {
		t.Errorf("CanSendToRevolut() = %v", err)
	}
	if b.Status() != banking.BatchDraft {
		t.Errorf("status = %s before Revolut has it", b.Status())
	}

	at := batchToday.Add(time.Hour)
	b.SentToRevolut("draft-1", at)

	if b.RevolutDraftID != "draft-1" || b.ExportedAt == nil || !b.ExportedAt.Equal(at) || b.Status() != banking.BatchExported {
		t.Errorf("batch = %+v", b)
	}
	if err := b.CanSendToRevolut(); !errors.Is(err, banking.ErrBatchRevolutSent) {
		t.Errorf("sent twice = %v", err)
	}

	sepaBatch, _, _ := banking.NewBatch("t-1", payingAccount(), batchInput(banking.BatchItemInput{DocumentID: "d1"}), map[string]banking.Payee{"d1": payee("d1", 100)}, batchToday)
	if sepaBatch.Method != banking.MethodSEPA || sepaBatch.CanExport() != nil {
		t.Errorf("a SEPA batch = %+v", sepaBatch)
	}
	if err := sepaBatch.CanSendToRevolut(); !errors.Is(err, banking.ErrBatchNotRevolut) {
		t.Errorf("SEPA to Revolut = %v", err)
	}
}
