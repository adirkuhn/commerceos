package vat

import "sort"

// text is a seeded name in the languages CommerceOS speaks.
type text struct{ en, nl, pt string }

func (t text) in(language string) string {
	switch language {
	case "nl":
		return t.nl
	case "pt-BR":
		return t.pt
	}
	return t.en
}

type seedCode struct {
	key   string
	name  text
	kind  Kind
	rate  int
	boxes []string
}

// The Dutch codes, after the boxes of the Dutch VAT return: 1a-1e
// domestic supplies, 2a domestic reverse charge, 3a-3c supplies abroad,
// 4a-4b supplies from abroad, 5b input VAT.
var netherlands = []seedCode{
	{"sales_high", text{"21% VAT", "21% btw", "IVA 21%"}, Sales, 2100, []string{"1a"}},
	{"sales_low", text{"9% VAT", "9% btw", "IVA 9%"}, Sales, 900, []string{"1b"}},
	{"sales_zero", text{"0% VAT", "0% btw", "IVA 0%"}, Sales, 0, []string{"1e"}},
	{"sales_reverse", text{"VAT reverse-charged (NL)", "Btw verlegd (NL)", "IVA revertido (NL)"}, Sales, 0, []string{"1e"}},
	{"sales_eu", text{"VAT reverse-charged (EU)", "Btw verlegd (EU)", "IVA revertido (UE)"}, Sales, 0, []string{"3b"}},
	{"sales_eu_services", text{"VAT reverse-charged (EU services)", "Btw verlegd (EU-diensten)", "IVA revertido (serviços UE)"}, Sales, 0, []string{"3b"}},
	{"sales_export", text{"Export outside the EU", "Export buiten de EU", "Exportação fora da UE"}, Sales, 0, []string{"3a"}},
	{"sales_exempt", text{"Exempt from VAT", "Vrijgesteld van btw", "Isento de IVA"}, Sales, 0, nil},
	{"purchase_high", text{"21% VAT", "21% btw", "IVA 21%"}, Purchase, 2100, []string{"5b"}},
	{"purchase_low", text{"9% VAT", "9% btw", "IVA 9%"}, Purchase, 900, []string{"5b"}},
	{"purchase_none", text{"No VAT", "Geen btw", "Sem IVA"}, Purchase, 0, nil},
	{"purchase_reverse_high", text{"21% VAT reverse-charged (NL)", "21% btw verlegd (NL)", "IVA 21% revertido (NL)"}, Purchase, 2100, []string{"2a", "5b"}},
	{"purchase_reverse_low", text{"9% VAT reverse-charged (NL)", "9% btw verlegd (NL)", "IVA 9% revertido (NL)"}, Purchase, 900, []string{"2a", "5b"}},
	{"purchase_eu_high", text{"21% VAT on EU purchases", "21% btw op inkoop uit de EU", "IVA 21% em compras da UE"}, Purchase, 2100, []string{"4b", "5b"}},
	{"purchase_eu_low", text{"9% VAT on EU purchases", "9% btw op inkoop uit de EU", "IVA 9% em compras da UE"}, Purchase, 900, []string{"4b", "5b"}},
	{"purchase_import_high", text{"21% VAT on imports outside the EU", "21% btw op invoer buiten de EU", "IVA 21% em importações fora da UE"}, Purchase, 2100, []string{"4a", "5b"}},
	{"journal_private_use", text{"21% VAT on private use", "21% btw op privégebruik", "IVA 21% sobre uso privado"}, Journal, 2100, []string{"1d"}},
}

var seeds = map[string][]seedCode{"NL": netherlands}

// SeedFor returns the codes a shop in country starts with, named in the
// shop's language. Countries without a seed start empty.
func SeedFor(country, language string) []Code {
	src := seeds[country]
	out := make([]Code, 0, len(src))
	for i, s := range src {
		out = append(out, Code{
			Key: s.key, Name: s.name.in(language), Kind: s.kind, RateBasisPoints: s.rate,
			Boxes: append([]string(nil), s.boxes...), Active: true, Position: i, IsDefault: s.key == "sales_high",
		})
	}
	if country == "NL" {
		out = append(out, OSSSeed(country, len(out))...)
	}
	return out
}

// Countries are the countries whose codes a shop can import, sorted.
func Countries() []string {
	out := make([]string, 0, len(seeds))
	for c := range seeds {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}
