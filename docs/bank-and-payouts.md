# Bank, payouts and balances

How to set up bank and payment provider accounts, import Stripe and Revolut payouts, and find out why a balance is wrong. General setup: [configuration.md](configuration.md).

## What the balances mean

| Account | Balance shown |
|---|---|
| Bank | What the books say, from the day they start. **Per statement** is the sum of the imported transactions. Neither is read live from the bank. |
| Stripe, Revolut Merchant | Sales booked on the provider, minus fees and payouts. This is the money the provider still owes you, normally a few days of sales. |
| Cash | What the books say about the cash register. |

**Total** adds all of them, so one wrong provider balance makes the total wrong.

A sale moves through the accounts like this:

```
order paid ─► invoice + payment ─► Stripe / Revolut Merchant ─► payout ─► bank
                                              └─► fees
```

If one of these steps is missing, a balance is wrong.

## 1. Add the accounts

Go to **Bank ▸ New account**:

- your bank account, kind **Bank account**, with its IBAN
- **Stripe**, kind **Payment provider**, provider Stripe
- **Revolut Merchant**, kind **Payment provider**, provider Revolut
- the cash register, kind **Cash**

A Revolut Business bank account and Revolut Merchant are two different accounts. Card sales go to Revolut Merchant first, and Revolut then pays them out to the bank account.

Set up the chart of accounts first, so each account gets a ledger account.

## 2. Get bank transactions

**Live connection**

1. Switch on **Settings ▸ Financial ▸ Bank connections ▸ Fetch transactions from banks**.
2. Connect with one of these:
   - **Enable Banking**, for most European banks. Make an application at enablebanking.com, add the redirect URL CommerceOS shows, then enter the application ID and upload the private key.
   - **Revolut Business**, with an API key that has *Accounts: Read* and *Transactions: Read*. Paste it under **Bank ▸ Bank connections**.
3. Transactions are fetched once a day. Access through Enable Banking expires, often after 90 or 180 days. You are told a week before.

Through Enable Banking only completed transactions are imported. Pending card payments follow later, so your balance can differ from the bank's app for a few days.

The account page compares the bank's booked balance with your own and shows the difference when they disagree. Some banks give no booked balance, only an available or expected one, which includes pending items. The page then says so and names the balance types the bank gave. Nothing is compared, so a missing or duplicate transaction is not flagged for that account.

**Statement files**

Use **Bank ▸ Import statement**. CAMT, MT940 and Revolut CSV files are recognised. For any other CSV, choose the columns once.

## 3. Import payout reports

A payout report lists the sales, refunds and fees in each payout. Importing it:

- matches each payout to the bank transaction that received it
- books the provider's fees
- links the sales in it to payments in CommerceOS

A bank statement cannot do this, because it only shows the net amount. Stripe and Revolut Merchant reports can be read automatically. Other providers' reports are uploaded by hand, for example once a month.

**Stripe, automatically**

1. Connect Stripe under **Integrations**, if it is not connected yet. CommerceOS reads the reports with that connection's key.
2. Open **Bank ▸ Stripe**. Under **Payout reports**, pick the day to read payouts from, and click **Read automatically**.

CommerceOS then asks Stripe for the report and reads it as an uploaded one. After that it reads the new days once a day. Each report starts a week before the last one ended, so a payout that settles late is still found. A long first period is read in parts of a month. **Sync now** takes the next step at once. **Stop reading** stops it; the payouts already read stay.

If the section shows that the key may not read reports, give the key read access to reports and files in Stripe. This is needed for a restricted key. Stripe only makes these reports with live data.

**Stripe, by hand**

1. Open the [Payout reconciliation report](https://dashboard.stripe.com/reports/reconciliation). It needs automatic payouts to be on in Stripe.
2. Choose the period. Start about a week before the first payout you need, so its sales are included.
3. Click **Download**, then choose **Itemized** and CSV. Do not choose Summary.
4. In CommerceOS, open **Bank ▸ Stripe ▸ Import payouts** and choose the file.

The file must have the columns `automatic_payout_id`, `automatic_payout_effective_at`, `balance_transaction_id`, `created`, `currency`, `gross`, `fee` and `reporting_category`. If you can choose columns, add `payment_intent_id` and `charge_id`: they make matching with orders more reliable.

**Revolut, automatically**

1. Connect Revolut under **Integrations**, if it is not connected yet. CommerceOS reads the payouts with that connection's Merchant API key.
2. Open **Bank ▸ Revolut Merchant**. Under **Payout reports**, check the day to read payouts from, and click **Read automatically**. When payouts were imported before, the day is already set to the day after the last one, so they are not read again.

Each day CommerceOS asks Revolut for the payouts completed since the last read, and for each one its payout statement. A payout is booked only when its movements add up to the amount paid out. **Sync now** and **Stop reading** work as for Stripe.

If the section shows that the key may not read reports, give the Merchant API key access to payouts and reports in Revolut Business.

**Revolut, by hand**

1. In Revolut Business, export the **Merchant reconciliation statement** of the merchant account as CSV. Start it before the first payout you need.
2. Open **Bank ▸ Revolut Merchant ▸ Import payouts** and choose the file. No column mapping is needed.

Revolut's rows name no payout. Each transfer out of the merchant balance ("Merchant payout to an internal account") is a payout. It pays out every sale and refund since the transfer before it. So:

- A payout that started before the statement's first day is only partly in the file. It is skipped, and the result names it. Export a statement that starts earlier to read it.
- Sales after the last transfer are not paid out yet. The next statement reads them.
- Card payments at the till (POS) have no order in CommerceOS. They show as "No matching payment".

**Other providers**

1. Export a CSV of merchant transactions from the provider. The menu and column names depend on the provider.
2. Check that each row has a **date, amount, payout ID and fee**. Without a payout ID the file cannot be used.
3. Open the provider's account under **Bank ▸ Import payouts** and choose the file.
4. The first time, choose which column holds what. The amount is the sale before fees. Also set the type column if there is one, so refunds, chargebacks and fees are recognised.

**Good to know**

- Importing the same report twice adds nothing.
- Payouts in a closed year or filed VAT period are kept, but not booked. The result lists them.
- "No matching payment" means the sale is not in the books on this provider account. Usually the order has no invoice, or its payment is on another account.

## 4. Add rules for payouts

Rules book new payouts on the provider account even before you upload the report. A report imported later uses that match and adds the fees.

Go to **Bank ▸ Rules ▸ New rule**. Make one rule per provider:

| Field | Stripe | Revolut Merchant |
|---|---|---|
| Direction | money in | money in |
| Condition | Counterparty contains `STRIPE` | Description contains `Merchant payout` |
| Then book it on | the Stripe account | the Revolut Merchant account |
| Book it by itself on import | on | on |

Check the text against a real payout in your own bank first: banks write it differently.

Rules only book transactions that are imported after the rule was made. For older ones, import the payout report, or open each transaction and match it by hand.

## 5. When a balance is wrong

Compare on the same day, and start with the bank account.

| What you see | Likely cause | What to do |
|---|---|---|
| The bank shows "no opening balance: from before the books start" | The statement has transactions from before the books start that no opening balance covers | Enter the [opening balance](configuration.md#7-opening-balance). The account page links to it |
| The bank shows "not booked yet" | Transactions since the start of the books are not booked | Match them under **Bank** |
| **Per statement** differs from the bank's app | Pending or very recent payments, or a missing or double transaction | Wait for the next fetch. If it stays, compare month-end balances with your bank to find the month |
| A provider balance keeps growing | Payouts are not matched to the provider, or fees are not booked | Import payout reports and add rules |
| A provider balance is negative | Payouts are booked, but the sales are not | Look for orders without an invoice, and for sales booked on another provider |
| One provider is too high and another too low | Sales are booked on the wrong provider, often after changing card terminal | See below |
| The suspense account (*Tussenrekeningen*) has a large balance | Bank transactions are not matched yet | Match them under **Bank** |

### Finding when you changed provider

If you don't know the date you changed card terminal, the payouts show it. Compare, week by week, the till sales with what each provider paid out. In the week of the change, one provider's payouts fall and the other's rise by about the till sales.

Remember that a weekly payout covers the days before it, and that fees make payouts slightly lower than sales.

### Moving payments to the right provider

Once you know when you changed provider, move the payments booked on the wrong one. Owners and admins open **Bank ▸ Move payments**.

1. Pick the account the payments are on now and the account they belong on. Both must be in the bookkeeping and in the same currency.
2. Pick the payment dates. You can narrow to one channel and one payment method code, to invoices without an order (an import), or to invoice numbers that start with some text, such as an imported series.
3. Click **Check**. Nothing is written yet. You see each payment, both balances now and after the move, and the day each change goes in the books.
4. Click **Move**. Each payment's journal entry is reversed and posted again on the other account. Amounts, invoices, revenue and VAT do not change.

- A payment dated in a filed VAT period or closed year is moved on the first open day, as any correction. The check says so.
- A payment that is part of a provider payout on its account stays, and is reported.
- Payments matched to a bank transaction are not booked on a provider account, so they are not listed.
- Running it again moves nothing twice.

### Opening balance after VAT was filed

CommerceOS refuses an opening balance dated before the books start, in a closed year or in a filed VAT period. If you already filed, the first date you can use is the day after the last filed period. That corrects today's balance, but earlier months stay wrong. Ask your accountant before you do this.

## Monthly routine

1. Check that the bank connection still works.
2. Check that the Stripe and Revolut Merchant accounts show no error under **Payout reports**. If Revolut is not read automatically, import its merchant reconciliation statement.
3. Match what is still open under **Bank**.
4. Compare each bank balance with the bank.
5. Check that provider balances are about a few days of sales.
6. Only then file the VAT return.
