# VAT return

**Bookkeeping ▸ VAT returns** (`/bookkeeping`) works out each VAT period's
Dutch return (*btw-aangifte*) from the journal: the boxes 1a to 5g, the EU
sales listing (ICP) and, on its own page, the one-stop shop (OSS). CommerceOS
does not send anything to the tax office. You file there yourself, with the
amounts shown here, and then mark the return filed in CommerceOS.

## What you need first

| What | Why |
|---|---|
| **Financial** module on | The VAT pages and their API are behind it. |
| A chart of accounts with VAT codes | The standard chart has them. Without it the list says *No VAT periods yet*. |
| **Settings ▸ Bookkeeping ▸ VAT return**: monthly or quarterly | Sets the periods. Filed periods stay as they are; the open ones after them follow a new choice. |
| Sales and purchases booked with their VAT code | Invoices, incoming documents and POS sales book it for you. A manual journal entry needs the VAT code on its lines. |

Who can do what:

| Action | Who |
|---|---|
| See the returns, the boxes and their records | Every role. |
| **Mark as filed** | Owners, admins, and a user whose group holds `finance.vat_returns.file`. |
| **Mark correction as filed** | The same, with `finance.vat_returns.correction`. |
| **Filed before CommerceOS…** | The owner only (`finance.vat_returns.filed_elsewhere`). |

Grant a rule on **Settings ▸ Users ▸ Groups**. Without it the button is
hidden, and the API answers `403 READ_ONLY_ROLE`.

## The list of returns

Each period, newest first, with its status:

| Status | Means |
|---|---|
| **Open** | The period has not ended yet. |
| **To file** | It ended and is not marked filed. |
| **Filed** | Marked filed: the amounts are kept as filed and the period is locked. |
| **Filed elsewhere** | Filed outside CommerceOS before you moved here (see below). |

**Changed since filing** marks a filed period that a later booking changed:
open it to see the correction.

## File a return

1. Open the period. The boxes show turnover and VAT in **whole euros,
   rounded in your favour**, as the tax office asks. **Total to pay / to
   reclaim** (5g) is what you pay or get back.
2. Check a box by opening it: each box name links to a page of its own,
   `/bookkeeping/vat/<period>/boxes/<box>`. It shows the box's turnover and
   VAT and every record counted in it: date, document, account, VAT code and
   amount. Each record links to its invoice, incoming document or journal
   entry, with its hover card. The records come 50 to a page.
   - A booking and its **reversal** in the same period add up to nothing,
     so they are hidden. **Show … cancelled records** shows them. A reversal of
     a booking from another period is never hidden, so the records shown
     always add up to the box.
   - The page, and whether cancelled records show, are in the link: share
     it, refresh it, or go Back from a record to the same place.
3. Check **EU sales listing (ICP)** below the boxes: box 3b per customer VAT
   number, goods and services apart. A sale without a customer VAT number is
   listed as a warning and cannot go into the ICP declaration: add the VAT
   number to the invoice's customer. With VIES checks on (**Settings ▸
   Lookups**), each number shows whether VIES found it valid.
4. Download what you need: **PDF** or **CSV** of the return, in the **File
   language** you pick, and **CSV** of the ICP listing.
5. File the return and the ICP declaration with the tax office (Mijn
   Belastingdienst Zakelijk).
6. Back here, **Mark as filed**. This keeps the amounts as filed and
   **locks the period**: nothing can be booked on or before its last day
   any more. It cannot be undone.

## A filed period changes: corrections

Nothing can be booked in a filed period any more, so a change to it is
booked in the next open period: a late invoice keeps its own document date,
and the reversal of a mistake points at the booking it cancels. The filed
return keeps its amounts,
and its page shows a **Correction of this filed period**: how many bookings,
and the difference per box. Each box of the correction links to its own
records too (`?correction=true`).

- Up to **€1,000** of VAT difference: it may go into the next return, where
  it already counts. Nothing else to do.
- More than **€1,000**: file a supplementary return (*suppletie*) with the
  tax office, then **Mark correction as filed**. Its amounts are kept as
  filed, and its bookings no longer count in the return of the period they
  are dated in, so nothing is declared twice.

Filed corrections are listed under **Filed corrections** on the period.

## Moved here from another bookkeeping app

Returns you already filed elsewhere would show as *To file*. As the owner,
use **Filed before CommerceOS…**, pick the **Last return you filed
elsewhere**, and confirm: that period and every earlier one are marked
**Filed elsewhere** and locked the same way. Their amounts are what the
journal held when you marked them, not what you paid, so they show nothing
to pay.

## One-stop shop (OSS)

**Bookkeeping ▸ One-stop shop (OSS)** (`/bookkeeping/vat/oss`) is for sales
to consumers in other EU countries:

- Below **€10,000** of EU distance sales in a year, those sales are charged
  Dutch VAT and count in the Dutch return.
- Past the threshold, or once you turn on **Registered for the one-stop shop
  (OSS)** in **Settings ▸ Bookkeeping**, they are charged the customer's
  country's VAT. They are left out of the Dutch return and listed per
  quarter here, per country and rate, to file in the OSS portal. Then use
  **Mark as filed** on the quarter.
- **VAT rates per EU country** are filled in from the EU's published rates.
  Check them before filing. A changed rate applies to new sales; what was
  booked keeps its rate.

## Common problems

| Symptom | Cause | Fix |
|---|---|---|
| *No VAT periods yet* | No chart of accounts. | Set it up in **Settings ▸ Bookkeeping**. |
| A sale is missing from a box | It was booked without a VAT code, or not booked yet. | Open the invoice or POS sale. A manual entry needs the VAT code on its lines. |
| **Mark as filed** is not shown | The period has not ended, or your role may not file. | Wait for the period's end, or ask for `finance.vat_returns.file`. |
| *This date is in a closed year or a filed VAT period.* | The booking is dated in a filed period. | Date it in an open period; it then shows as a correction of the filed one. |
| An EU sale shows as missing in the ICP listing | The customer has no VAT number. | Add it to the customer, then credit and re-issue the invoice if it was sent. |

See also: [To classify](to-classify.md), [Bank and payouts](../bank-and-payouts.md),
[Glossary](../glossary.md).
