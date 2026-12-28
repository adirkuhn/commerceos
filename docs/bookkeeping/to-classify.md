# To classify

The **suspense account** (role `suspense`, RGS `BSchTusTov`, code 1900 in the
standard chart: *To sort out* / *Nog uit te zoeken* / *A classificar*) holds
money the books cannot place yet. **Bank ▸ To classify**
(`/bank/to-classify`) shows its balance and works it down to zero, as the
"to classify" list in Moneybird does.

## Configure

Nothing extra to set up. It needs:

| What | Why |
|---|---|
| **Financial** module on | The page and its API are behind it (`RequireModule(financial)`). |
| A chart of accounts with a suspense account | The standard chart has one. Without one the balance is 0 and *Other lines* has no link. |
| Bank accounts with transactions (import, live feed or typed in) | The bank tab lists their open transactions. |

Who can do what:

| Action | Who |
|---|---|
| See the page, both lists | Every role. |
| **Match** / **Find transaction** | Owners, admins, and a user whose group holds `finance.bank_transaction_matches.create` (the same rule as matching from the bank account). |
| **Book elsewhere** | Owners, admins, and a user whose group holds `finance.waiting_payment_account.update`. |

Grant a rule on **Settings ▸ Users ▸ Groups**. Without it the buttons are
hidden, and the API answers `403 READ_ONLY_ROLE`.

## How it works

### What ends up on the suspense account

| Source | Posted as |
|---|---|
| A bank transaction, or the part of it that nothing is matched to yet | The bank line against suspense (`posting.ForTransaction`: the rest goes to suspense). |
| A payment typed in on a sales invoice or an incoming document, not yet matched to its bank transaction ("waiting") | Suspense against debtors / creditors (`posting.ForInvoicePayment`). The money is somewhere, so the debt is paid, but it is not in a bank account yet. |
| Anything else | Purchase lines with no category, receipt differences, foreign currency rounding, manual journal entries, opening balances, and lines from an import (Moneybird's unclassified balances). |

When a bank transaction and its waiting payment are matched, both suspense
lines are reposted and cancel out.

### The page

The header shows:

- **Suspense balance**: the account's balance since the books start (the period lock's `BooksFrom`), opening balance included.
- **Open bank transactions**: how many there are and how much of them is unexplained, from the books start on.
- **Waiting payments**: how many there are and their total, money in positive.
- **Other lines (journal)**: what neither list explains, `balance − payments + bank`. It links to the suspense account's page in the journal (`/bookkeeping/accounts/<id>`). Clear those lines with a journal entry, or by fixing the document they came from.

When all three are zero the page says the account is clear.

**Bank transactions** tab (`?tab=bank`): every account's transactions that are
not fully matched, newest first. Each opens on its own account
(`/bank/<account>?tx=<id>`) to be matched with an invoice, a document, a
category or a transfer, as usual.

**Waiting payments** tab (`?tab=payments`, with `q`, `direction=in|out`,
`page`): each payment with its document and party (links with hover cards),
and the bank transaction that most likely pays it. That suggestion is the
bank's own payment search (RF reference, number in the text, amount, IBAN,
name, date), and only its *best* one is shown. Per payment:

- **Match**: links the suggested transaction to the payment in one click (`POST /bank-transactions/{id}/matches` with `payment_id`, so the typed-in payment is linked rather than added again).
- **Find transaction**: the Link payment dialog, which searches all transactions.
- **Book elsewhere**: the money never reaches a bank account of the shop. For example a customer paid a partner privately, it was set off against a loan, or it is a cost. Pick the account. Bank, cash, payment provider (RGS `BLim…`), debtors, creditors, VAT, suspense and archived accounts are not offered, and the server refuses them too (`SUSPENSE_ACCOUNT_NOT_FOR_PAYMENT`). Booking raises `invoices.payment.booked` or `incoming.payment.booked`, and the document's postings move from suspense to that account.

A payment dated before the books start is not listed. A payment in a locked
period cannot be booked elsewhere (`409`).

### API

The contract is `backend/api/suspense/openapi.yaml`, generated with
oapi-codegen, and every request and response is validated against it.

| Method & path | What |
|---|---|
| `GET /api/v1/suspense-account` | Balance, bank totals, payment totals, other, clear. |
| `GET /api/v1/waiting-payments?direction=&q=&from=&to=&page=&per_page=` | Waiting payments with the suggested transaction; `per_page` max 100, default 20. |
| `PUT /api/v1/waiting-payments/{kind}/{payment_id}/account` `{ "ledger_account_id": "<uuid>" }` | Book elsewhere; `kind` is `invoice` or `incoming`. 204. |

Errors:

| Code | Status | When |
|---|---|---|
| `SUSPENSE_DIRECTION` | 422 | `direction` is not `in` or `out`. |
| `SUSPENSE_PAYMENT_KIND` | 422 | `kind` is not `invoice` or `incoming`. |
| `SUSPENSE_PAYMENT_NOT_FOUND` | 404 | No waiting payment with that id. It may be matched or booked already. |
| `SUSPENSE_ACCOUNT_NOT_FOR_PAYMENT` | 422 | The account cannot take a payment (see above). |
| `PERIOD_LOCKED` | 409 | The payment's day is in a closed year or a filed VAT period. |

### Code map

| Layer | Where |
|---|---|
| Domain | `domain/suspense` (payments, totals, summary, filter, reader port); `domain/ledger/paid_elsewhere.go` (`TakesPaymentElsewhere`, also used by the Moneybird import). |
| Use cases | `application/suspense/service.go` (`Summary`, `WaitingPayments`, `BookElsewhere`). |
| Repository | `infrastructure/repositories/suspense_repo.go` (waiting payments over invoices and incoming documents, bank totals). |
| HTTP | `infrastructure/handlers/suspense` (handler, wiring, adapters to the bank's payment search and to the documents' `BookPaymentOn`). |
| Admin | `frontend/src/bank/toClassify`; actions `bank.toClassify.match` and `bank.toClassify.bookElsewhere` in `auth/actionRules.json`. |
| E2E | `frontend/e2e/to-classify.e2e.ts`. |
