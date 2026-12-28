# Owners: legal form, partners, profit split

Who owns the business, and how each year's result becomes theirs. In a
**VOF** (partnership) and an **eenmanszaak** (sole trader) the profit is
the owners' own: each partner pays income tax on their share. A **BV**
keeps its profit. The figures for each partner's income-tax return are on the
[income-tax page](income-tax.md).

## Configure

| What | Where |
|---|---|
| **Financial** module on | The pages and the API are behind it. |
| A chart of accounts | Partners get their equity accounts in it (**Settings ▸ Chart of accounts**). |
| Owner or admin | Only they change the legal form, partners and splits; every role reads. |

Steps:

1. **Bookkeeping ▸ Owners ▸ Partners.** Pick the **legal form**.
2. **Add partner** for each partner (VOF up to 5, eenmanszaak 1). Each opens on their own page.
3. Under **Profit split per year**, open a year and set each partner's labour fee, interest % and share %. A year with one partner needs none: they get it all.
4. Close the year as usual (**Bookkeeping ▸ Years & periods**). The split is booked in the closing entry.

## How it works

### Partners and their accounts

Partner *n* (1 to 5) gets three equity accounts under their RGS heading:

| Partner | Capital | Private deposits | Private withdrawals | Default numbers |
|---|---|---|---|---|
| 1 | `BEivKapOnd` | `BEivKapPrs` | `BEivKapPro` | 0510 / 0511 / 0512 |
| 2–5 | `BEivKa<n>Ond` | `BEivKa<n>Prs` | `BEivKa<n>Pro` | 05n0 / 05n1 / 05n2 |

If the chart already has an account with that RGS code (for example one
imported from Moneybird), that account is used. Otherwise a new one is
added. When a default number is taken, a letter is added (`0521a`). Book
a partner's private payments on their deposits or withdrawals account,
for example from the bank ("Book elsewhere" on **To classify**, or a bank
rule).

A partner is in a year when they joined by its end, did not leave before
its start, and are not archived. **Archive** keeps a partner's accounts
and past years but leaves them out of new splits.

### The split

Per year and per partner, in this order:

1. **Labour fee** (arbeidsvergoeding): a fixed amount.
2. **Interest** on their capital the day before the year starts. A negative capital earns none.
3. **Share** of what is left, profit or loss. The shares add up to 100%.

The amounts are worked out to the cent. A cent left over goes to the
largest remainder, so the parts always add up to the result.

### At the year close

The closing entry first brings the profit and loss accounts to zero on
the result account (0900), as before. For a VOF or eenmanszaak it then
also:

- moves the result from 0900 to each partner's capital, by the split;
- closes each partner's private deposits and withdrawals into their capital.

A closed year keeps the partners its split was booked for, even when
one is archived later. Its split reads the result without the closing
entry, so it shows the shares as they were booked.

The year cannot be closed until the split can be booked. The close dialog
says why and links to the split (`OWNERS_SPLIT_MISSING`,
`OWNERS_SPLIT_NOT_WHOLE`, `OWNERS_SPLIT_PARTNERS`, `OWNERS_NO_PARTNERS`).
Reopening the year reverses the whole closing entry. A closed year's split
can only be changed after reopening (`OWNERS_YEAR_CLOSED`, 409).

### Events

`bookkeeping.legal_form.changed`, `bookkeeping.partner.created` (plus
`bookkeeping.ledger_account.created` for each account added),
`bookkeeping.partner.updated`, `bookkeeping.partner.archived`,
`bookkeeping.profit_split.set`. The close raises
`bookkeeping.financial_year.closed` as before. See `docs/events.md`.

Merging a partner's equity account into another account is refused
(merging another account into it is fine).

### API

The contract is `backend/api/owners/openapi.yaml`. Every request and
response is validated against it.

| Method & path | What |
|---|---|
| `GET/PUT /api/v1/legal-form` | `{ "legal_form": "vof" }`; the answer also says `splits_profit` and `max_partners`. |
| `GET /api/v1/partners`, `POST /api/v1/partners` | List; add `{ name, joined_on }` (201). |
| `GET/PUT /api/v1/partners/{id}` | One partner; change `{ name, joined_on, left_on }` (null clears a date). |
| `POST /api/v1/partners/{id}/archive` | Archive. |
| `GET/PUT /api/v1/financial-years/{id}/profit-split` | The split, what it gives each partner of the result so far, and `problem`; set `{ shares: [...] }`. |

### Code map

| Layer | Where |
|---|---|
| Domain | `domain/owners` (legal form, partner, RGS accounts, split, closing lines) |
| Use cases | `application/owners` (also the year close's `periods.Distribution`) |
| Year close | `application/periods/service.go` (`Distribution` port) |
| Repository | `infrastructure/repositories/owners_repo.go`, migration `912_owners.sql` |
| HTTP | `infrastructure/handlers/owners` |
| Admin | `frontend/src/owners` |
| E2E | `frontend/e2e/owners.e2e.ts` |
