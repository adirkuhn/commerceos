# Invoicing past orders

An order rule invoices orders from the day it is switched on. Paid orders from before then have no invoice. Invoices ▸ **Invoice past orders** invoices them in one go.

## How it works

1. Pick a date range. You can also pick one channel (webshop, till, bol…) and one payment method code, such as `revolut_cc`.
2. Click **Check**. Nothing is written yet. You see every order in the range that has no invoice and is not cancelled or failed, oldest first, with its status.
3. Click **Invoice N orders**. Each ready order gets its invoice, which is issued with the order's checkout payment recorded on the payment method's account. Nothing is emailed to the customer.

One run takes at most 200 orders. If a range holds more, the check says so: run again after the first run, or pick a shorter range.

## What each order gets

- The invoice is made the same way as **Invoice** on the order: the order's customer and billing details, every line as charged, and shipping and fees. Refunds made before the invoice are already taken off.
- It is dated today and numbered in the order the orders were placed.
- The payment is recorded on the day the order was paid, in the shop's timezone, as when you issue an order's invoice by hand.
- An order is never invoiced twice. An order invoiced in the meantime, by hand or by a rule, is skipped and reported.

## Why an order is not ready

| Status | What to do |
|---|---|
| The payment method has no account | Give the method an account in Settings ▸ Payment methods, then check again. |
| The account is not in the bookkeeping yet | Add the account to the books, then check again. |
| The payment differs from the invoice | The order's paid amount and its invoice total are not the same. Invoice the order by hand and record its payment. |
| Not paid at checkout | The order was paid later, for example cash on delivery or a bank transfer. Invoice it by hand and match its payment. |
| Every item was refunded | There is nothing to invoice. |
| In a filed VAT period or closed year | See below. |

Only ready orders are invoiced. The rest stay without an invoice.

## Orders in a filed VAT period

The VAT of an invoice goes in the period it is issued, so an order from a period you already filed would put its VAT in the current period. Such orders are left out unless you tick **Also invoice … orders dated in a filed VAT period or closed year**. Then their VAT goes in the current period, and their payment is recorded on today's date.
