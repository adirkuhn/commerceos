# Income tax: what each partner copies into their return

**Bookkeeping ▸ Owners ▸ Income tax** (`/bookkeeping/income-tax?year=&partner=`)
shows, per financial year and per partner of a VOF or eenmanszaak, the
figures for their income-tax return (*aangifte inkomstenbelasting*, the
*winst uit onderneming* part). It only shows values. Nothing is filed:
you copy them into the Belastingdienst's form yourself.

> Check the figures against the Belastingdienst's own explanation, or
> with your adviser. The page holds what the books know and what you tell
> it about each partner's year.

## Configure

1. Set up **Owners** first: legal form, partners and the year's profit split (see [owners.md](owners.md)).
2. Give the chart's accounts RGS codes where you can (an imported or default chart has them). An account without one goes by its type and is marked *by type (no RGS code)*.
3. Add the assets bought in the year in **Fixed assets** (with their purchase date and cost excluding VAT): they are the year's investments for the KIA.
4. Per partner, tick **hours criterion** (at least 1,225 hours on the business) and **starter** where they apply.
5. Open **Check or change the figures** and check the year's tax figures against the linked sources.
6. Close the year (**Years & periods**) before you copy: an open year's figures can still change, and the page says so.

Only owners and admins see this page and its API. A partner's tax
figures are personal, so a read-only user gets a 403 on reads too.

## What it shows

**Per partner**

| Part | What |
|---|---|
| Share of the result | Labour fee + interest on capital + share of the rest, by the year's profit split. 0 while the split has a problem (the page says which one and links to the split). |
| Fiscal corrections | What the tax counts differently from the books. Positive raises the profit (fines, the non-deductible part of mixed costs), negative lowers it. Entered here with a description, kept per partner and year, and allowed on a closed year. |
| Profit from the business | Share + corrections, before the entrepreneur's deductions. |
| Deductions | Profit before the KIA − their part of the KIA = **winst uit onderneming**; − zelfstandigenaftrek − startersaftrek (the *ondernemersaftrek*) − MKB-winstvrijstelling = **taxable profit from the business**. See below. |
| Business capital | Capital at the start (the day before the year) + share of the result + private deposits − private withdrawals (+ anything booked on the capital account itself) = at the end. For a closed year the end ties to the capital account's balance. |

**The business (whole firm)**

The balance sheet at the start and end of the year, and the profit and
loss for the year, in the return's lines. Each line folds open to its
accounts, which link to their ledger.

| Line | RGS codes |
|---|---|
| Immateriële / Materiële / Financiële vaste activa | `BIva` / `BMva` / `BFva` |
| Voorraden, Onderhanden werk | `BVrd`, `BPro` |
| Vorderingen op handelsdebiteuren, Overige vorderingen | `BVorDeb`, other `BVor` |
| Effecten, Liquide middelen | `BEff`, `BLim` |
| Ondernemingsvermogen | `BEiv`, plus the result of a year not closed yet |
| Voorzieningen, Langlopende schulden | `BVrz`, `BLas` |
| Schulden aan leveranciers, Overige kortlopende schulden | `BSchCre`, other `BSch` |
| Netto-omzet, Inkoopwaarde van de omzet | `WOmz`, `WKpr` |
| Personeelskosten, Afschrijvingen | `WPer`, `WAfs` |
| Huisvestingskosten, Kosten van vervoermiddelen, Verkoopkosten | `WBedHui`, `WBedAut` + `WBedTra`, `WBedVkk` |
| Andere kosten | other `WBed`, taxes |
| Financiële baten en lasten | `WFbe` (net: costs show as negative) |

An account with no RGS code, or with a code from the other statement,
goes in its type's line: fixed assets → tangible fixed assets, current
assets → other receivables, revenue → turnover, expenses → other costs,
and so on. The year's closing entry is left out of the profit and loss.

Each amount has a copy button. It copies **whole euros** (rounded half
away from zero), as the form takes them.

## Deductions

The page works them out in the return's order:

1. **KIA** (kleinschaligheidsinvesteringsaftrek). The year's investments are the assets bought in it, each costing at least the minimum (€450). The owners can leave out an asset that does not count: a passenger car, land, a dwelling, an asset mostly let out. The KIA is taken from the table on the business's **total**, then split over the partners by their share of the rest in the profit split. A sole owner takes all of it. While a VOF's split is not set yet, the partners get equal parts (the page says the split is missing).
2. **Zelfstandigenaftrek**, only with the hours criterion ticked. It is at most the profit, unless the partner is a starter; the page says so when it stops at the profit. Carrying the rest to the next nine years is not worked out.
3. **Startersaftrek**, with the hours criterion and starter both ticked.
4. **MKB-winstvrijstelling**: its percentage of the profit less the two deductions above. It needs no hours criterion. On a loss it lowers the loss.

Not covered: the AOW-age reduction of the deductions, carried-forward zelfstandigenaftrek, the disinvestment addition (*desinvesteringsbijtelling*), MIA/EIA, the *oudedagsreserve* (gone since 2023) and the *fiscale oudedagsreserve* release. Enter such items as fiscal corrections.

### Tax figures per year

The figures come from the Belastingdienst's tables. The app knows 2025 and 2026:

| | 2025 | 2026 |
|---|---|---|
| Zelfstandigenaftrek | €2,470 | €1,200 |
| Startersaftrek | €2,123 | €2,123 |
| MKB-winstvrijstelling | 12.70% | 12.70% |
| Urencriterium | 1,225 hours | 1,225 hours |
| KIA, minimum per asset | €450 | €450 |
| KIA 28% of the investment | €2,901 to €70,602 | €2,901 to €71,683 |
| KIA fixed amount | €19,769 up to €130,744 | €20,072 up to €132,746 |
| KIA then less 7.56% of the part above | up to €392,230 | up to €398,236 |

For another year the page starts from the nearest year it knows and says to check the figures. **Check or change the figures** (`/bookkeeping/income-tax/figures?year=`) shows them with their sources. There you can save the shop's own figures for the year, or go back to the app's.

## How it works

- `domain/incometax`: the line mapping (`LineOf`), `NewBalance`, `NewResults`, `NewCapital`, and the correction rules (description 1–200 characters, amount ≠ 0, at most 20 per partner and year).
- `application/incometax`: reads the year's split through the owners use case, then the chart, the balances on the day before the year and on its last day, the year's movements without the closing entry, and the corrections. Setting corrections records `bookkeeping.income_tax_corrections.set` (entity: the year; data: partner_id, corrections, total_minor).
- `domain/incometax` also holds the deductions: `BuiltIn` (the figures above), `KIATable.Deduction`, `KIAInvestments`, `ShareOf` (to the cent, largest remainder) and `NewDeductions`.
- Setting the figures, the KIA exclusions and a partner's facts records `bookkeeping.income_tax_params.set`, `bookkeeping.income_tax_kia.set` and `bookkeeping.income_tax_partner_year.set` (entity: the year).
- Storage: `income_tax_corrections` (migration 913), per year and partner, replaced as a whole; `income_tax_years` (the year's own figures, NULL for the app's, and the assets left out of the KIA) and `income_tax_partner_years` (hours criterion, starter), migration `20261231500000`. All are removed with their year when the years are laid out again.

### API

Contract: `backend/api/incometax/openapi.yaml`.

| Method & path | What |
|---|---|
| `GET /api/v1/financial-years/{id}/income-tax` | The year's figures: `balance`, `results`, `partners` (with `facts` and `deductions`), `split_problem`, `params` (with `source`: `built_in`, `estimated` or `shop`) and `kia`. |
| `PUT /api/v1/financial-years/{id}/income-tax/partners/{partner_id}/corrections` | `{ "corrections": [{ "description": "Fines", "amount_minor": 50000 }] }`. Replaces them and returns the figures again. 404 for a partner not in the year, 422 `INCOMETAX_*`. |

| `PUT /api/v1/financial-years/{id}/income-tax/partners/{partner_id}/facts` | `{ "meets_hours": true, "starter": false }`. |
| `PUT /api/v1/financial-years/{id}/income-tax/kia` | `{ "excluded_asset_ids": ["…"] }`. Each must be an asset bought in the year, else 422 `INCOMETAX_KIA_ASSET_NOT_OF_YEAR`. |
| `PUT /api/v1/financial-years/{id}/income-tax/params` | `{ "params": { … } }` sets the year's own figures (amounts in minor units, percentages in basis points, `sources` a list of links); `{ "params": null }` goes back to the app's. 422 `INCOMETAX_PARAMS_INVALID` when they cannot be right. |

The writes' rules are `finance.income_tax_corrections.update`, `finance.income_tax_partner_years.update`, `finance.income_tax_kia.update` and `finance.income_tax_params.update`, owner/admin only.
