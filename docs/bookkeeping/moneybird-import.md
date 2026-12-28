# Moneybird import

Copies a Moneybird administration into a shop's books once, so the shop can
keep its bookkeeping in CommerceOS and stop using Moneybird. Running it again
takes in only what is new; nothing comes in twice.

Moneybird is a trademark of its owner. CommerceOS is not affiliated with
Moneybird; the import only reads the shop's own administration with the API
token the shop gives it.

## Configure

| What | Where |
|---|---|
| `INTEGRATIONS_ENCRYPTION_SECRET` | Environment of the **api** and the **scheduler**. Encrypts the saved Moneybird token. Must be the same in both. |
| Scheduler running | The import runs in `cmd/scheduler` (polls every 15 s). Without the scheduler an import stays *Waiting*. |
| Owner account | Only the shop's owner (`customer_owner`) can save a token and start, stop or resume an import. |
| Moneybird token | Moneybird → your user settings → Developers → *personal API token* (read access to the administration). |

Steps in the app:

1. **Settings ▸ Import from Moneybird.**
2. Paste the token, **Find administrations**. Once Moneybird accepts the token it is saved encrypted and never shown again (remove it on the same page).
3. Pick the administration, **Start import**. You can leave the page; progress is shown per step.
4. When it is *Done*, read the problem list (records that need a look) and the notes (things the import set up, such as a VAT code it added).

A shop without a chart of accounts gets one from Moneybird's ledger accounts;
a shop with a chart has Moneybird's accounts matched to it by RGS code and the
rest added.

## How it works

The import is a job (`moneybird_imports`) worked on by the scheduler in runs of
at most 4 minutes; between runs its progress is saved, so a restart goes on
where it stopped. A run that fails (Moneybird down, rate limited) is tried
again after 1, 2, 4 … up to 30 minutes, and the job stops after 8 failures in a
row; **Go on** resumes it with the token pasted again. A rejected token stops
it at once.

Each record goes in through the shop's own use case, exactly as if typed in
here: it is validated, stored, raised as an event and posted to the books.
Every record taken in is linked to its Moneybird id
(`moneybird_import_links`), which is why a second run skips it.

### Steps, in order

| Step | Moneybird | Becomes |
|---|---|---|
| `ledger_accounts` | Ledger accounts | Chart accounts (matched by RGS code, else added). Moneybird's bank accounts' own ledger accounts are left out: the bank's ledger here is posted from its transactions. |
| `tax_rates` | Tax rates | VAT codes (the shop's matching code, else one is added — a note). |
| `sales_invoices` | Sales invoices | Invoices with their lines and payments. Drafts are left out. An invoice already here (same number and total) is linked, not stored twice. |
| `external_sales_invoices` | External sales invoices (till, webshop) | Invoices, every year. |
| `purchase_invoices`, `receipts` | Purchase invoices, receipts | Incoming documents with their lines, categories, files and payments. A document already here (same file, or same supplier, reference and total) is linked. |
| `contacts` | Contacts no document named | Customers. A contact that matches a customer or supplier only by company name is **held for review**: merge or add it on the import page. |
| `financial_accounts` | Bank accounts | Bank accounts (found by IBAN, else added). |
| `financial_mutations` | Bank transactions, every year | Bank transactions, matched as in Moneybird: the documents they paid, VAT returns paid, parts booked on a category. A row already here from a bank feed or statement is adopted, not added twice. |
| `assets` | Fixed assets | Assets with their depreciation plan and accounts. A sold or scrapped asset is a problem: record the disposal by hand. |
| `journal_documents` | General journal documents (entries booked by hand) | Journal entries — see below. |
| `originals` | Sales invoice PDFs | The invoices' originals, last (one request each). |

Not imported: products, quotes, recurring invoice schedules, VAT return
history, projects, time entries.

### Journal entries (`journal_documents`)

Entries Moneybird booked by hand — a lease or loan, corrections, opening
balances — are general journal documents. Without them the balance sheet here
cannot match Moneybird's.

Each document is booked as **one manual journal entry**, dated as in
Moneybird, described `Moneybird journal: <reference>`:

- Every row books its debit less its credit on the account its Moneybird ledger
  account became, in Moneybird's row order; rows without an amount are left out.
- A row's contact becomes the line's customer or supplier (on the creditors
  account the supplier first, on any other account the customer first). A
  contact that did not come in leaves the line without a party.
- The entry is posted through the journal's poster: checked against the chart
  and the period lock, raised as `bookkeeping.journal_entry.posted`, and
  reversible by hand in **Bookkeeping ▸ Journal** like any manual entry.

Refused, as a problem on the import page (nothing booked elsewhere):

| Code | Why |
|---|---|
| `MONEYBIRD_IMPORT_JOURNAL_ACCOUNT_MISSING` | A row books on a ledger account that did not come in (for example a bank account's own). Book the entry by hand. |
| `MONEYBIRD_IMPORT_JOURNAL_UNBALANCED` | Debits and credits differ. |
| `MONEYBIRD_IMPORT_JOURNAL_EMPTY` | Fewer than two rows with an amount. |
| `MONEYBIRD_IMPORT_JOURNAL_NO_ACCOUNT` | A row with an amount has no ledger account. |
| `PERIOD_LOCKED` / `BEFORE_BOOKS_START` | The date is in a closed year or filed VAT period, or before the books start. Reopen the period or move the books' start, then import again. |

**Year-end closings** (`journal_type: fiscal_year_ending`) are not booked;
they get a note. Moneybird's closing moves a year's result into equity; here
that is done by closing the year in **Bookkeeping ▸ Periods**, which also keeps
the year's profit and loss account readable. Booking Moneybird's closing as
well would move the result twice.

## After the import: check it

Compare **Bookkeeping ▸ Reports ▸ Balance sheet** (granularity *month*) with
Moneybird's balance sheet for the same month-ends. Every row should match. A
difference points at a record in the problem list; once it is fixed (or
booked by hand), run the import again.

## Before cancelling Moneybird

Dutch law asks you to keep the records for 7 years. Before the subscription
ends, download from Moneybird the audit file (XAF) of every year and the PDFs
of invoices and documents, even after the import.

## Code

| Layer | Where |
|---|---|
| Records as Moneybird writes them, pure mapping | `backend/domain/mbimport` (`journal.go` for journal documents) |
| The job, steps and their use cases | `backend/application/mbimport` (`run.go`, `journal_documents.go`) |
| Into the shop's use cases | `backend/infrastructure/mbimporttargets` |
| Moneybird API client | `backend/infrastructure/moneybirdapi` |
| API contract | `backend/api/mbimport/openapi.yaml` |
| Screen | `frontend/src/mbimport` |
