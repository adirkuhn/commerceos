# Invoice emails

Invoices, credit notes and payment reminders go out by email with their own Message Center templates, in the shop's [email look](email-look.md), with the PDF attached (and the UBL file when you ask for it). Message Center ▸ *Templates*, category *Invoices*:

| Template | Goes with |
|---|---|
| Invoice to pay | an invoice with something left to pay |
| Invoice already paid | an invoice with nothing left to pay (paid at checkout, or before it was sent) |
| Credit note | a credit note; it names the invoice it credits |
| Payment reminder | a reminder for a late invoice, by hand or on the workflow's schedule |

Every shop gets the four, in English, Dutch and Portuguese. No automation rule sends them: the invoices send them, by hand, by an order rule, planned, from a recurring invoice or as a reminder. So they have no *Enabled* switch, and a rule cannot use them.

## What they say

An invoice of an order names the order the customer knows, `#{{order_number}}`, not the invoice number (that is on the PDF), and greets the customer by first name. A credit note names the order of the invoice it credits. An invoice without an order names the invoice.

The variables: `customer_name`, `customer_first_name`, `order_number`, `invoice_number`, `invoice_date`, `due_date`, `amount`, `unpaid`, `payment_reference`, `iban`, `account_holder`, the shop's `store_name`, `store_email` and `store_phone`. A credit note adds `credit_note_number` and `credited_invoice_number`; a reminder adds `reminder_count` and `days_overdue`.

## A workflow's own text

A workflow (Settings ▸ *Workflows*) can still have its own email or reminder text, per language. Where it has one, that text goes instead of the template, in the shop's frame, and the template in the Message Center lists the workflow and its languages with a link to it. While a workflow's text is the standard one, the template goes. In a workflow's own text `{customer_first_name}` and `{order_number}` can be used too.

## The send form

The send form starts from the template's subject and message, with the values in braces (`{order_number}`), and says which template it is from. Sent unchanged, the email goes as the template, in the shop's look. Changed by hand, it goes as you wrote it, in the shop's frame. A planned email is filled in when it goes: one paid in between goes with *Invoice already paid*.
