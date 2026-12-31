# Document and account emails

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

So do the emails about a customer's account, sent by the shop's site or the customer pages, each with its link as a button in the shop's colour:

| Template | Category | Goes with |
|---|---|---|
| Sign-in link | Customer account | a shopper asking to sign in on the shop's site; the link works once |
| Newsletter confirmation | Customer account | a newsletter signup; the subscriber is subscribed once they confirm, and can unsubscribe from it |
| New email address: confirm | Customer account | a customer changing their email address, to the new address; the shop approves the change after |
| Email address changed | Customer account | to the old address, once the shop approved the change |
| WhatsApp confirmation link | Customer account | a customer asking for shipment updates on WhatsApp; the link confirms their number |

And the email to a supplier about a purchase order's missing, damaged and lost items, in the shop's language:

| Template | Category | Goes with |
|---|---|---|
| Supplier issues | Suppliers | a purchase order's issues, emailed (or copied) from its page; the items grouped by kind, each in the supplier's own words |

The purchase order's page starts the email and the copied text from it, for the issues you picked. Sent unchanged, it goes as the template, in the shop's look; changed, as you wrote it, in the shop's frame.

Every notification your notification settings email to your team goes in one template too, its words the notification's own:

| Template | Category | Goes with |
|---|---|---|
| Team notification | Team | every notification emailed to the team (Settings ▸ *Notifications*): its title, message and a link to open it |

How long a link works (`{{minutes}}`, `{{days}}`, `{{hours}}`) comes from the link itself, so the text always says the truth. The sent-message history keeps these emails without their working links.

Every shop gets them, in English, Dutch and Portuguese. No automation rule sends them: the documents send them, by hand, by an order rule, planned, from a recurring invoice, as a reminder, in a bulk send or when a quote is signed; the shop's site and the customer pages send the account emails, a purchase order's page the supplier issues, the notifications the team notification. So they have no *Enabled* switch, a rule cannot use them, and no new template starts from one.

## What they say

They greet the customer by first name. An invoice of an order names the order the customer knows, `#{{order_number}}`, not the invoice number (that is on the PDF). A credit note names the order of the invoice it credits. An invoice without an order names the invoice. The signed quote greets no one by name, as it goes to the shop too.

The variables:

- Invoices: `customer_name`, `customer_first_name`, `order_number`, `invoice_number`, `invoice_date`, `due_date`, `amount`, `unpaid`, `payment_reference`, `iban`, `account_holder`. A credit note adds `credit_note_number` and `credited_invoice_number`; a reminder adds `reminder_count` and `days_overdue`.
- Quotes: `customer_name`, `customer_first_name`, `quote_number`, `quote_date`, `valid_until` (empty for a quote without an end date), `amount`; the online quote adds `link`.
- Order confirmation: `customer_name`, `customer_first_name`, `order_number`, `order_date`, `amount`.
- Sign-in link: `customer_first_name` (when the shop knows the shopper), `link`, `minutes`.
- Newsletter confirmation: `confirm_link`, `unsubscribe_link`, `days`; `store_name` is the shop's site's name.
- New email address: `customer_first_name`, `new_email`, `link`, `hours`. Email address changed: `customer_first_name`, `new_email`.
- WhatsApp confirmation link: `customer_first_name`, `link`, `hours`.
- Supplier issues: `supplier_name`, `po_ref` (`#` and the start of the order's id), `order_date`; per kind `has_missing`/`missing_items`, `has_damaged`/`damaged_items`, `has_lost`/`lost_items`, each item with `quantity`, `item`, `supplier_code`, `reason`, and a missing one with `ordered` and `received`.
- Team notification: `title`, `message`, `link` (empty when the notification opens nothing). The subject is `CommerceOS: {{title}}`; the title and message come in the company language.
- All: the shop's `store_name`, `store_email` and `store_phone`.

## Topics

Message Center ▸ *Templates* lists every template under its topic: Orders (confirmations, status changes, refunds, changed items), Shipping, Invoices, Quotes, Customer account, Suppliers, Stock, Team and Other (your own). The buttons above the list show one topic; the address keeps it (`?topic=account`), so a refresh or a shared link opens the same list.

## A workflow's own text

A workflow (Settings ▸ *Workflows*) can still have its own invoice email, reminder or online quote text, per language. Where it has one, that text goes instead of the template, in the shop's frame (an online quote's with the button under it), and the template in the Message Center lists the workflow and its languages with a link to it. While a workflow's text is the standard one, the template goes. In a workflow's own invoice texts `{customer_first_name}` and `{order_number}` can be used too.

## The send form

The send form starts from the template's subject and message and says which template it is from, with a link to it. An invoice's values stay in braces (`{order_number}`), filled in when it goes; an online quote's `{link}` is made when it goes. Sent unchanged, the email goes as the template, in the shop's look. Changed by hand, it goes as you wrote it, in the shop's frame. A planned invoice email is filled in when it goes: one paid in between goes with *Invoice already paid*, and one whose invoice moved to another workflow goes with that workflow's email.
