# Changes while packing

While picking or packing an order, staff can refund an item that is not there, replace it, or add an item that was not ordered. This page explains what each change does to the money, the invoice and the message to the customer.

## Adding an item

On the packing page, **Add item** opens a panel. Scan the product, or type its SKU, barcode or name. A code that matches exactly picks the product. Otherwise the matching products are listed.

Then choose:

- **Freebie**: the item goes in the box for free.
- **New item**: the item is charged. Its price starts from what the product sells for today: the sale price while a sale runs, else its normal price. You can change it.

A new item at a price of 0 is added as a freebie. The button then says **Add as free**.

Added items are listed under **Added to the box**, with their photo, SKU, quantity and price (or Free). You can remove one until packing is finished.

## Refunds and added items together

When the same order has both refunded items and items added with a price, the added items are taken off the refund. The customer is paid back the difference.

Example: three items worth €10.41 are refunded, and a €7.99 jar is added. The customer is paid back €2.42.

- **The added items cost less than the refund.** The rest is paid back as usual: automatically through the payment method, or by hand.
- **They cost the same or more.** Nothing is paid back. The refund shows as **Paid with the added items**.
- **They cost more.** Nothing is charged automatically. The invoice stays open for the difference, shown as **Still to pay**.

Free items, and items shipped without, change nothing.

When there are several refunds, the deduction is split between them in proportion to their value, to the cent.

The review screen shows these amounts before you finish: refunded items, items added with a price, to pay back, and still to pay.

## The invoice

- **The invoice is still a draft** (the usual case while packing): it is made again from the order. The refunded items come off, and the added items go on. The customer's payment at checkout and the refund paid back settle it.
- **The draft was edited by hand**: its lines are left as they are. A refund flags it for review.
- **The invoice was already issued**: it never changes. A refund gets a credit note instead. An item added for the refund goes on that credit note as a positive line with its own VAT, while the credit note stays below zero. A refund of 10.41 with an item of 7.99 added makes a credit note of −2.42, which is the money paid back.
- **The added items cost as much as the refund or more**, or no refund has a draft credit note, or that credit note was edited by hand: no document changes. The shop gets a notification, linked to the order, to invoice the items by hand. Deleting the draft credit note does the same for the items that were on it.

A refund keeps two amounts: the value of its items, which the invoice or credit note uses, and the money paid back, which is what the payment method sends.

## Packing left open when the order ships

The carrier scan can mark an order shipped while its packing is still open. When that packing holds changes waiting (a refund, a replacement, an added item), the order stays in the packing queue, marked **Shipped – finish packing**, and the order page warns with a link to the open packing. Open it and finish it: the changes are applied then, never by themselves. A shipped order with no changes waiting leaves the queue, and a new packing cannot start on a shipped order.

## The message to the customer

The packing message lists the added items with their price. It shows the deduction and what is paid back, or what is still to pay. It never promises a refund of €0.00.

If you never edited the packing message templates, they get these new texts once. Templates you edited keep your words. In those, the `refund_total` variable is now the amount paid back.

The new template variables are:

| Variable | What it is |
|---|---|
| `refund_total` | What is paid back |
| `refund_due` | The same, but empty when nothing is paid back |
| `refunded_total` | The value of the refunded items |
| `added_total` | The items added with a price |
| `added_due` | The same, but empty when there are none |
| `still_to_pay` | What the customer still owes; empty when nothing |
| `extra_items[].price` | An added item's price; empty when it is free |

Use the empty ones in a block, so the text shows only when there is a value:

```text
{{#still_to_pay}}Still to pay: {{still_to_pay}}{{/still_to_pay}}
```
