package bankfile

import (
	"errors"
	"testing"
	"time"
)

func col(i int) *int { return &i }

func TestParseMapped_AmountColumnWithDecimalComma(t *testing.T) {
	data := []byte("Datum;Naam;Rekening;Bedrag;Omschrijving;Kenmerk\n" +
		"03-11-2026;Example Client B.V.;NL02 RABO 0123 4567 89;1.234,56;Invoice 2026-0001;E2E-1\n" +
		"04-11-2026;Hosting Company;;-25,50;Monthly hosting;\n")
	m := CSVMapping{Delimiter: ';', DecimalComma: true, DateFormat: "dd-mm-yyyy", SkipRows: 1,
		Date: 0, Counterparty: col(1), IBAN: col(2), Amount: col(3), Description: col(4), Reference: col(5)}

	got, err := ParseMapped(data, m)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("entries = %d, want 2", len(got))
	}
	first := got[0]
	if first.Amount != 123456 || first.ContraName != "Example Client B.V." || first.ContraAccount != "NL02RABO0123456789" ||
		first.Message != "Invoice 2026-0001" || first.TransactionID != "E2E-1" || !first.Date.Equal(day("2026-11-03")) {
		t.Errorf("first = %+v", first)
	}
	if got[1].Amount != -2550 || got[1].ContraAccount != "" {
		t.Errorf("second = %+v", got[1])
	}
}

func TestParseMapped_DebitAndCreditColumns(t *testing.T) {
	data := []byte("date,description,debit,credit\n2026-11-01,Fee,10.00,\n2026-11-02,Refund,,4.50\n2026-11-03,Odd,-3.00,\n")
	m := CSVMapping{Delimiter: ',', DateFormat: "yyyy-mm-dd", SkipRows: 1, Date: 0, Description: col(1), Debit: col(2), Credit: col(3)}

	got, err := ParseMapped(data, m)
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{-1000, 450, -300}
	for i, w := range want {
		if got[i].Amount != w {
			t.Errorf("row %d amount = %d, want %d", i, got[i].Amount, w)
		}
	}
}

func TestParseMapped_SkipsEmptyAndZeroRows(t *testing.T) {
	data := []byte("2026-11-01|5.00\n\n2026-11-02|0.00\n")
	got, err := ParseMapped(data, CSVMapping{Delimiter: '|', DateFormat: "yyyy-mm-dd", Date: 0, Amount: col(1)})
	if err != nil || len(got) != 1 {
		t.Fatalf("got %+v, %v; want one entry", got, err)
	}
}

func TestParseMapped_ReadsWindows1252(t *testing.T) {
	data := []byte("01.11.2026\tCaf\xe9 Voorbeeld\t-3,20\n")
	got, err := ParseMapped(data, CSVMapping{Delimiter: '\t', DecimalComma: true, DateFormat: "dd.mm.yyyy", Date: 0, Counterparty: col(1), Amount: col(2)})
	if err != nil || len(got) != 1 || got[0].ContraName != "Café Voorbeeld" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestParseMapped_RefusesBadRows(t *testing.T) {
	cases := map[string]struct {
		data string
		m    CSVMapping
	}{
		"bad date":       {"2026/13/45;1,00\n", CSVMapping{Delimiter: ';', DecimalComma: true, DateFormat: "yyyy-mm-dd", Date: 0, Amount: col(1)}},
		"bad amount":     {"2026-11-01;abc\n", CSVMapping{Delimiter: ';', DateFormat: "yyyy-mm-dd", Date: 0, Amount: col(1)}},
		"missing column": {"2026-11-01\n", CSVMapping{Delimiter: ';', DateFormat: "yyyy-mm-dd", Date: 0, Amount: col(3)}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := ParseMapped([]byte(tc.data), tc.m)
			var row *RowError
			if !errors.As(err, &row) || row.Row != 1 {
				t.Fatalf("err = %v, want a RowError on row 1", err)
			}
		})
	}
}

func TestCSVMapping_Validate(t *testing.T) {
	ok := CSVMapping{Delimiter: ';', DateFormat: "dd-mm-yyyy", Date: 0, Amount: col(1)}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	bad := []CSVMapping{
		{Delimiter: ':', DateFormat: "dd-mm-yyyy", Amount: col(1)},
		{Delimiter: ';', DateFormat: "d/m/y", Amount: col(1)},
		{Delimiter: ';', DateFormat: "dd-mm-yyyy"},
		{Delimiter: ';', DateFormat: "dd-mm-yyyy", Amount: col(1), Debit: col(2), Credit: col(3)},
		{Delimiter: ';', DateFormat: "dd-mm-yyyy", Debit: col(2)},
		{Delimiter: ';', DateFormat: "dd-mm-yyyy", Amount: col(1), SkipRows: 21},
		{Delimiter: ';', DateFormat: "dd-mm-yyyy", Amount: col(-1)},
	}
	for i, m := range bad {
		if !errors.Is(m.Validate(), ErrInvalidMapping) {
			t.Errorf("case %d: want ErrInvalidMapping", i)
		}
	}
}

func TestPreviewCSV_GuessesTheSeparator(t *testing.T) {
	data := []byte("a;b;c\n1;2;3\n4;5;6\n7;8;9\n")
	sep, rows, err := PreviewCSV(data, 2)
	if err != nil || sep != ';' || len(rows) != 2 || rows[1][2] != "3" {
		t.Fatalf("sep %q rows %v err %v", sep, rows, err)
	}
}

func TestParse_PlainCSVIsUnknown(t *testing.T) {
	if _, _, err := Parse([]byte("a;b\n1;2\n")); !errors.Is(err, ErrUnknownFormat) {
		t.Fatalf("err = %v", err)
	}
	_ = time.Now
}
