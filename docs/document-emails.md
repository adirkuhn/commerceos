# Document emails

Invoices, credit notes, payment reminders, quotes and order confirmations go out by email with their own Message Center templates, in the shop's [email look](email-look.md), with the PDF attached (and an invoice's UBL file when you ask for it). Message Center ▸ *Templates*:

| Template | Category | Goes with |
|---|---|---|
| Invoice to pay | Invoices | an invoice with something left to pay |
| Invoice already paid | Invoices | an invoice with nothing left to pay (paid at checkout, or before it was sent) |
| Credit note | Invoices | a credit note; it names the invoice it credits |
| Payment reminder | Invoices | a reminder for a late invoice, by hand or on the workflow's schedule |
| Quote | Quotes | a quote to read |
| Quote to answer online | Quotes | a quote the customer accepts with a signature or declines online; its link is a button in the shop's colour |
| Quote signed online | Quotes | the signed quote, to whoever accepted it and to the shop |
| Order confirmation (PDF) | Purchase | a sales order's confirmation |

Every shop gets them, in English, Dutch and Portuguese. No automation rule sends them: the documents send them, by hand, by an order rule, planned, from a recurring invoice, as a reminder, in a bulk send or when a quote is signed. So they have no *Enabled* switch, a rule cannot use them, and no new template starts from one.

## What they say

They greet the customer by first name. An invoice of an order names the order the customer knows, `#{{order_number}}`, not the invoice number (that is on the PDF). A credit note names the order of the invoice it credits. An invoice without an order names the invoice. The signed quote greets no one by name, as it goes to the shop too.

The variables:

- Invoices: `customer_name`, `customer_first_name`, `order_number`, `invoice_number`, `invoice_date`, `due_date`, `amount`, `unpaid`, `payment_reference`, `iban`, `account_holder`. A credit note adds `credit_note_number` and `credited_invoice_number`; a reminder adds `reminder_count` and `days_overdue`.
- Quotes: `customer_name`, `customer_first_name`, `quote_number`, `quote_date`, `valid_until` (empty for a quote without an end date), `amount`; the online quote adds `link`.
- Order confirmation: `customer_name`, `customer_first_name`, `order_number`, `order_date`, `amount`.
- All: the shop's `store_name`, `store_email` and `store_phone`.

## A workflow's own text

A workflow (Settings ▸ *Workflows*) can still have its own invoice email, reminder or online quote text, per language. Where it has one, that text goes instead of the template, in the shop's frame (an online quote's with the button under it), and the template in the Message Center lists the workflow and its languages with a link to it. While a workflow's text is the standard one, the template goes. In a workflow's own invoice texts `{customer_first_name}` and `{order_number}` can be used too.

## The send form

The send form starts from the template's subject and message and says which template it is from, with a link to it. An invoice's values stay in braces (`{order_number}`), filled in when it goes; an online quote's `{link}` is made when it goes. Sent unchanged, the email goes as the template, in the shop's look. Changed by hand, it goes as you wrote it, in the shop's frame. A planned invoice email is filled in when it goes: one paid in between goes with *Invoice already paid*, and one whose invoice moved to another workflow goes with that workflow's email.
