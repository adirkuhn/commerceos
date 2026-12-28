# Income tax: what each partner copies into their return

**Bookkeeping ▸ Owners ▸ Income tax** (`/bookkeeping/income-tax?year=&partner=`)
shows, per financial year and per partner of a VOF or eenmanszaak, the
figures for their income-tax return (*aangifte inkomstenbelasting*, the
*winst uit onderneming* part). It only shows values. Nothing is filed:
you copy them into the Belastingdienst's form yourself.

> Check the figures against the Belastingdienst's own explanation, or
> with your adviser. The page holds what the books know. Entrepreneur's
> deductions (zelfstandigenaftrek, MKB-winstvrijstelling, KIA) are not
> worked out yet.

## Configure

1. Set up **Owners** first: legal form, partners and the year's profit split (see [owners.md](owners.md)).
2. Give the chart's accounts RGS codes where you can (an imported or default chart has them). An account without one goes by its type and is marked *by type (no RGS code)*.
3. Close the year (**Years & periods**) before you copy: an open year's figures can still change, and the page says so.

Only owners and admins see this page and its API. A partner's tax
figures are personal, so a read-only user gets a 403 on reads too.

## What it shows

**Per partner**

| Part | What |
|---|---|
| Share of the result | Labour fee + interest on capital + share of the rest, by the year's profit split. 0 while the split has a problem (the page says which one and links to the split). |
| Fiscal corrections | What the tax counts differently from the books. Positive raises the profit (fines, the non-deductible part of mixed costs), negative lowers it. Entered here with a description, kept per partner and year, and allowed on a closed year. |
| Profit from the business | Share + corrections, before the entrepreneur's deductions. |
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

## How it works

- `domain/incometax`: the line mapping (`LineOf`), `NewBalance`, `NewResults`, `NewCapital`, and the correction rules (description 1–200 characters, amount ≠ 0, at most 20 per partner and year).
- `application/incometax`: reads the year's split through the owners use case, then the chart, the balances on the day before the year and on its last day, the year's movements without the closing entry, and the corrections. Setting corrections records `bookkeeping.income_tax_corrections.set` (entity: the year; data: partner_id, corrections, total_minor).
- Storage: `income_tax_corrections` (migration 913), per year and partner, replaced as a whole. It is removed with its year when the years are laid out again.

### API

Contract: `backend/api/incometax/openapi.yaml`.

| Method & path | What |
|---|---|
| `GET /api/v1/financial-years/{id}/income-tax` | The year's figures: `balance`, `results`, `partners`, `split_problem`. |
| `PUT /api/v1/financial-years/{id}/income-tax/partners/{partner_id}/corrections` | `{ "corrections": [{ "description": "Fines", "amount_minor": 50000 }] }`. Replaces them and returns the figures again. 404 for a partner not in the year, 422 `INCOMETAX_*`. |

The write's rule is `finance.income_tax_corrections.update`, owner/admin only.
