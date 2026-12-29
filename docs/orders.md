# Quotes, sales orders and refunds

How a sale goes from a quote to an order, and how money goes back to the
customer. Picking, packing and shipping are where the order goes next; see
[Changes while packing](packing-changes.md) for what can change there.

## What you need first

| What | Why |
|---|---|
| Products with a price | Quotes and orders are made from them. |
| A warehouse | An order takes its stock from one. |
| For orders from a shop: the sales channel connected | WooCommerce, Bol, the storefront and the POS bring their own orders in; see [Configuration](configuration.md). |
| For online quote answers: the workflow switched on | Off by default; see below. |

Who can do what:

| Action | Who |
|---|---|
| See quotes, orders and refunds | Every role. |
| Make, change and send quotes | Every role (staff writes). |
| **New sales order** | Owners, admins, and a user whose group holds `oms.sales_orders.create`. |
| **Edit** an order | `oms.sales_orders.update`. |
| **Mark as paid** / **Remove payment** | `oms.sales_orders.mark_paid` / `oms.sales_order_payment.delete`. |
| **Email the confirmation…** / **Mark as sent…** | `oms.sales_orders.send`. |
| **Delete sales order** | `oms.sales_orders.delete`. |
| A refund's actions (**Mark as paid**, **Try again**, **Make credit note**…) | `oms.line_item.refund`. |
| Refund settings | `oms.sales_order_refund_settings.update`, `oms.woocommerce_refund_methods.update`. |

Grant a rule on **Settings ▸ Users ▸ Groups**. Without it the button is
hidden, and the API answers `403 READ_ONLY_ROLE`.

## Quotes

**Quotes** (`/quotes`) lists every quote: number, reference, customer, lines,
discount and total, with a **Status** filter.

### Make a quote

1. **New quote**. Pick the customer in **Quote for**, and set **Date**,
   **Valid until** and a **Reference** (*What it is for*).
2. Choose **Prices include VAT** or **Prices exclude VAT**.
3. Add lines by searching **Search products or SKU codes**, or **Add free
   line** for something that is not a product. Each line has its own VAT:
   a product's line takes the product's rate, a free line needs one picked
   (**Pick VAT**). **Margin** shows what the quote earns.
4. The quote saves itself as a draft (**Draft saved**). A draft has no
   number yet: it gets one with **Make final**.

### Send it

**Send ▸ Send by email…** sends it with the PDF attached, now or later.
**Send ▸ Mark as sent…** is for a quote you sent yourself. A draft is made
final first.

With **Let the customer accept or decline online**, the email holds a link to
the quote's own page (`/q/…`, no login). There the customer can **Accept the
quote** (they draw a signature, then **Sign and accept**) or **Decline**,
with an optional reason. Once accepted, the shop and the customer both get
the signed PDF by email. **View the online page** shows you what the
customer sees.

Online answers are off until you switch them on in the quote's workflow,
**Settings ▸ Workflows** (a quote follows its customer's workflow, else the
shop's default):

- **Customers can accept or decline quotes online**, with **Link valid
  (days)** (30 by default; each email makes a new link).
- **The shop can sign a quote before sending it**, which adds **Sign for
  the shop**.
- **Make a sales order as soon as a quote is accepted**, from the warehouse
  in **Stock from warehouse**.

### Statuses

| Status | Means |
|---|---|
| **Draft** | Being written; no number. |
| **Final** | Numbered, not sent yet. |
| **Sent** | Emailed, or marked as sent. |
| **Accepted** / **Declined** | The customer's answer on the online page. |
| **Expired** | Past **Valid until**, or its online link ran out. |

### From quote to order

**More ▸ Make a sales order…** asks for the **Warehouse** and, if you want
one, an **Order number**. The order is created as *Processing* at the
quote's prices and takes its stock from that warehouse. Short of stock, it
offers **Create anyway**: the order then shows up under stock issues. Made
twice, it asks before it makes **another order**. The order shows where it
came from (**From quote**).

## Sales orders

**Sales orders** (`/sales-orders`) holds every order: from WooCommerce, Bol,
the storefront, the POS, WhatsApp, and the ones made here (**Manual**).
Filter by **Status**, **Channel** and **Fulfilment**, or with **Needs
review**, **Due to ship today** and **Refund to pay**.

### Make an order by hand

**New sales order**. While you fill it in, it is a draft (listed under
**Drafts**): *A draft has no number and takes no stock until you create the
order.* The number is given automatically (`CO-…`) unless you type one.
Start it as **Awaiting payment**, **Paid**, or **Pending (stock not taken)**.

### On an order's page

- **Order journey**: paid, picked, packed, shipped.
- **Payments**, **Shipments**, **Refunds**, **Notes** and the **Timeline** of
  everything that happened to it.
- **Edit**: only an order made here, before it is picked or shipped.
  Orders from a sales channel change in their channel.
- **Mark as paid** / **Remove payment**.
- **Email the confirmation…**, **Mark as sent…**, **Order confirmation
  (PDF)**.
- **Convert to invoice**: see the invoices guide. For many paid orders at
  once, see [Invoicing past orders](past-order-invoices.md).
- **Print picking list**, then on to picking, packing and shipping.
- **Cancel order**: it gets the status *Cancelled*, and the stock it took
  goes back. The same goes for an order that *Failed*.

### Statuses

**Pending**, **Awaiting payment**, **Processing**, **On hold**,
**Shipped**, **Completed**, **Cancelled**, **Refunded**, **Partially
refunded**, **Failed**. An order from a sales channel follows that channel's
status. The payment has its own status next to it (**Paid**, **Awaiting
payment**…).

## Refunds

### Where a refund is made

A refund is recorded **while packing** the order: pick the line, set it to
**Refund**, enter the **Quantity to refund**, and **Confirm refund**. Money
only moves once packing is finished. Picking sends you to packing for this.
See [Changes while packing](packing-changes.md).

Refunds made directly in the WooCommerce admin are not read back into
CommerceOS.

### Paying it back

**Refunds to pay** (`/refunds-to-pay`) lists every refund that still has to
reach the customer, filtered by **State**, **Paid back through** and
**Sales channel**. A refund is **To pay back** until it is **Paid back**.
How it gets there depends on the payment method:

- **Settings ▸ Payment methods ▸ Send refunds automatically**: Stripe and
  Revolut refunds are sent for you (**Sending**, then **Paid back
  automatically**). A failed one shows **Failed**, with **Try again**.
- **WooCommerce refunds**, per Woo payment method, **Pay back**: **Through
  the gateway**, **Record in WooCommerce only**, or **By hand** (the
  default). **Max order age (days)** and **Check again after (hours)** set
  how far back and how often it checks.
- By hand: pay the customer yourself, then **Mark as paid**, or **Match** it
  to the bank transaction. **Refund not needed** closes one that needs no
  money.

### The credit note

- Invoice still a draft: the refunded item simply comes off its lines.
- Invoice already issued: a refund from packing makes the credit note
  itself. Otherwise use **Make credit note** on the order's refund.
- The money paid back is recorded on the invoice as a negative payment.

### Telling the customer

**Message Center** sends **Refund issued** (and **Refund needs manual
review** to the shop). For WooCommerce orders only when **Send the refund
messages for WooCommerce orders too** is on. See
[Refund messages](refund-messages.md).

## Returns

There is no returns (RMA) flow yet. A refund does not put stock back. To
take a returned item into stock, book it in the warehouse yourself. Only
when packing replaces an item can the original go back to stock (**Return
original quantity to stock**). A cancelled or failed order puts back all the
stock it took.

## Common problems

| Message | Cause | Fix |
|---|---|---|
| *Make the quote final first.* | Sending or converting a draft through the API. | **Make final**, then try again. |
| *The expiry date can’t be before the quote date.* | **Valid until** is before **Date**. | Move one of them. |
| *A product on this quote is no longer active…* | A line's product was archived. | Remove or replace the line. |
| *Online answering is switched off in this quote's workflow.* | Online answers are off. | Switch them on in **Settings ▸ Workflows**. |
| *This order can no longer be edited…* | It is from a sales channel, or already picked, shipped or closed. | Change it in its channel, or cancel it and make a new one. |
| *A cancelled or failed order can't be marked as paid.* | — | Make a new order. |
| *This order is refunded or partially refunded…* | Removing the payment of a refunded order. | Use a credit note or a refund instead. |
| *The order has no issued invoice to credit this refund on.* | **Make credit note** with no issued invoice. | Issue the invoice first, or let the refund come off the draft. |

See also: [Glossary](glossary.md), [Bank and payouts](bank-and-payouts.md).
