# Refund messages

The customer gets one email for each refund of their order: "Refund issued" once the money is paid back, or "Refund under review" while staff check it first. Both are built-in templates in Message Center ▸ Templates, with their rules in Automations.

## What the message says

"Refund issued" names:

- the refunded item and the amount paid back;
- what is left of the order, or that the order is now refunded in full;
- the credit note, attached as a PDF, when the refund's credit note is issued.

Templates can use `refund_amount`, `item_name`, `quantity`, `refunded_total` (every refund of the order paid back so far), `remaining_total`, `refund_full` (true once the whole order is paid back) and `credit_note_number`. A block shows its words only for a full refund, or (with `^`) only for a partial one:

```text
{{#refund_full}}Your order is now refunded in full.{{/refund_full}}
{{^refund_full}}Left of your order: {{remaining_total}}{{/refund_full}}
```

"Refund issued" is only sent once the refund is paid back: by its payment route (Stripe, Revolut, WooCommerce), matched by staff to one the route made, or marked paid by hand. It never says money was paid back when it was not.

## One refund, one message

- A refund is told once. The same refund told again (an event delivered twice, a retry) sends nothing; two partial refunds of one order are two messages.
- A refund that packing already told the customer about ("items changed" with the customer message on) gets no "Refund issued" or "Refund under review" as well.
- A credit note issued after the message went out is not sent in a second message. Send it from the invoice page if the customer needs it.
- An order without an email address sends nothing; Sent messages shows it as skipped, with the reason.

Sends are kept in Message Center ▸ Sent and ask for a read receipt, like the other customer emails.

## WooCommerce and Bol orders

WooCommerce emails its own refunds, and Bol tells its customers itself, so their orders are left out by default (the rules' condition *channel_tells_refund = false*):

- **Bol** orders never get these messages.
- **WooCommerce** orders get them once you switch on Message Center ▸ Automations ▸ *Messages for WooCommerce orders* ▸ *Send the refund messages for WooCommerce orders too*. It starts off, so a shop keeps today's behaviour until it chooses.

**Refunds made in the WooCommerce admin are not reported.** CommerceOS does not import them, so it sends no message for them. If you switch on these messages and switch off WooCommerce's own refund email, customers refunded from the WooCommerce admin get no message: refund those from CommerceOS, or keep WooCommerce's email on.

## What changed

Before, the refund rules skipped every WooCommerce and Bol order, the message gave only the amount, and a refund marked paid by hand sent nothing. An unchanged refund rule was moved to the new condition, and templates whose words were never edited got the new words.
