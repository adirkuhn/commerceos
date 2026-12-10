# Chart of accounts schemes

| File | Scheme | Source | Licence |
|---|---|---|---|
| `nl-rgs-3.8.csv` | Referentie Grootboekschema (RGS) 3.8, MKB edition | [referentiegrootboekschema.nl](https://www.referentiegrootboekschema.nl/definitieve-versie-rgs-38) | Free of licence costs; the RGS initiative adopted [CC0](https://www.referentiegrootboekschema.nl/voorstel-licentievrij-gebruik-rgs) |
| `nl-rgs-3.8-additions.csv` | Accounts CommerceOS suggests beside RGS 3.8 | CommerceOS | AGPL-3.0, as the rest of the code |

Columns: `code,reference,name,description,debit_credit,level,parent,basic`.
Level 1 is the statement (B balance sheet, W profit and loss), level 2 a
heading, level 3 a section, level 4 an account. `basic` marks the codes the
scheme recommends for small businesses.

## Additions

The official file is kept as published. A retail shop needs a few accounts
RGS 3.8 has no code for; they live in `nl-rgs-3.8-additions.csv`, in the
same columns, and are loaded after the scheme (`Item.Addition`). Each sits
in an official section (`parent`) and reports under it: an account set up
from one takes the section's RGS code as its taxonomy, never a code of its
own. The code (section code plus three letters) and the number are ours;
a test checks that neither clashes with RGS and that the number lies
within its section's range (its first four digits).

| Code | Number | Name | Section | Why |
|---|---|---|---|---|
| `WKprInhDvb` | 7005025 | Derving en bederf handelsgoederen | WKprInh Inkoopwaarde handelsgoederen (7005000) | Spoilage and goods past their date, apart from count differences (7005020 Voorraadverschillen). RGS has write-down provisions on the balance sheet only. |
| `BVorTusMol` | 1105110 | Tussenrekening Mollie | BVorTus Tussenrekeningen (1105000) | Money a payment provider holds until its payout. RGS has one 1105100 Tussenrekeningen betalingen for all; these follow it. |
| `BVorTusStr` | 1105120 | Tussenrekening Stripe | BVorTus | idem |
| `BVorTusPpl` | 1105130 | Tussenrekening PayPal | BVorTus | idem |
| `BVorTusBol` | 1105140 | Tussenrekening bol.com | BVorTus | Marketplace sales until bol.com pays out. |
| `WBedAdlTbp` | 4210045 | Transactiekosten betaalproviders | WBedAdl Administratieve lasten (4210000) | Fees payment providers and marketplaces keep, apart from 4210040 Bankkosten; the payment fees use books here. |

Where RGS has the account, the chart takes RGS's own: gift cards and store
credit outstanding are 1209170 Vouchers uitstaand (`BSchOvsVou`), packaging
4202270 Verpakkingsmaterialen (`WBedEemVpm`).

Every chart set up from RGS gets these accounts (`retail` in
`domain/ledger/plan.go`), whatever sections are ticked. Charts set up
before keep their accounts and uses as they are.
