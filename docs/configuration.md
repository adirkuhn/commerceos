# Configuring CommerceOS

This guide takes a new shop from an empty installation to working sales, stock, bank and books. Follow the steps in order: later steps use what earlier ones set.

- Installing the server and its environment variables: [deploy.md](deploy.md).
- Bank accounts, Stripe and Revolut payouts, and wrong balances: [bank-and-payouts.md](bank-and-payouts.md).

Most settings can only be changed by an owner or admin. **Settings ▸ Company ▸ Set-up checklist** shows which of the main steps are done.

## Before you start

Have these ready:

- company details: legal name, address, VAT number, KVK number, IBAN
- the day your books start in CommerceOS, always the first of a month
- the balance of every bank, cash and payment provider account at the start of that day
- which VAT returns you already filed somewhere else
- API keys for the services you want to connect

**Decide the start date first.** The opening balance is dated on that day. Once a VAT return is filed in CommerceOS, its period is locked and the opening balance can no longer be dated in it.

## 1. Server

Environment variables hold infrastructure only: database, storage, domains and secrets. Everything else is set in the admin. The full list, with comments, is in [`deploy/prod/.env.example`](../deploy/prod/.env.example).

| Variable | Note |
|---|---|
| `JWT_SECRET` | Must equal the identity server's secret, or nobody can sign in. |
| `INTEGRATIONS_ENCRYPTION_SECRET` | Encrypts stored API keys and passwords. Back it up and never change it: a new value makes every stored key unreadable. |
| `S3_BUCKET`, `S3_PRIVATE_BUCKET` | Must be two different buckets. Files in the first are public; invoices and receipts go in the second. |
| `HTTP_PORT` | Must be `80` in production. |

## 2. Company

Under **Settings ▸ Company**:

1. **Company**: legal name, address, VAT number, KVK number and IBAN. These are printed on invoices.
2. **Localization**: set the timezone and save it. Until you do, dates follow UTC, and a late evening payment can land on the wrong day. Also set currency, date format and language.
3. **Modules**: switch on what the shop uses. A module that is off leaves the menu, but keeps its data. A module says which others it needs; Financial needs Invoices, for example.
4. **Sender identities** (optional): other trading names your documents go out as.
5. **Appearance** (optional): how the admin looks.

## 3. Users

Under **Users & Roles**, give each person a role. Users can read but not change anything by default. To let them change specific things, add them to a group with those permissions.

## 4. Email and documents

1. **Settings ▸ Channels & integrations ▸ Integrations**: connect email with your SMTP host, port, user name, password and From address.
2. **Settings ▸ Sales & documents ▸ Document layouts**: add your logo and check the quote, order and invoice layouts.
3. **Settings ▸ Account ▸ Notifications**: choose what shows in the bell and what is emailed, and to whom.

## 5. VAT and chart of accounts

Under **Settings ▸ Financial**:

1. **VAT**: pick your country and import its VAT codes. Say whether the product prices you type include VAT.
2. **Chart of accounts**: start from your country's standard chart, or start empty with only the accounts the books need. Ask your accountant which they prefer.
3. **Bookkeeping**:
   - **Start of your books**: the month your books start. Only the owner can change it. Documents dated earlier are kept but not booked.
   - **Financial year starts in** and **VAT return** (monthly or quarterly).
   - **Registered for the one-stop shop (OSS)**, if you are.
   - **Account uses**: which ledger account each use posts to. Check payment fees here if you use Stripe or Revolut.
   - **Stock in the books** (optional): books the value of your stock from a start date.
4. **Exchange rates** (optional): type rates in, or take the European Central Bank's.

If you filed VAT returns in another program for periods after your start date, open **Bookkeeping ▸ VAT returns ▸ Filed before CommerceOS…** and mark them, so they no longer show as to file. Enter the opening balance first (step 7).

## 6. Bank and payment accounts

Under **Bank**, add an account for each place your money is: every bank account, the cash register, and each payment provider such as Stripe or Revolut Merchant. Then connect the bank or import statements.

Steps and pitfalls: [bank-and-payouts.md](bank-and-payouts.md).

## 7. Opening balance

**Do this before you file a VAT return in CommerceOS.**

Open **Bookkeeping ▸ Opening balance**. Use the day your books start as the date, and enter what you had and owed on that day:

- each bank and cash account
- money Stripe or Revolut still owed you
- what each customer owed you and what you owed each supplier, one line per customer or supplier
- the counter side, usually equity, so that debit and credit are equal

Take the amounts from bank statements or your accountant's closing balance, not from a sum of imported transactions: one missing transaction makes that sum wrong.

The account form under **Bank** also has an opening balance. For an account with a ledger account, that one only changes the **Per statement** figure. The books use the one on this page.

Saving again replaces the opening balance. The old one is reversed, not deleted.

## 8. Payment methods

Under **Settings ▸ Financial ▸ Payment methods**, choose where the money of each payment code goes. A code only appears after an order has used it, so come back here after the first orders arrive.

- Webshop card and iDEAL payments go to the provider that handles them, not to the bank account.
- Till payments go to the provider of the card terminal, and cash to the cash account.
- Bank transfer and cash on delivery are "Not paid at checkout".

A payment on an order without a mapped method is not recorded on the invoice.

**When you change card terminal or provider, change this mapping on the same day.** It applies to payments recorded from then on. Payments already recorded stay on the old account, and there is no bulk action to move them yet ([#325](https://github.com/adirkuhn/commerceos/issues/325)).

## 9. Invoices

Under **Settings ▸ Sales & documents ▸ Workflows**:

1. Check the invoice number format, payment term, payment text and email.
2. Add an **Order → invoice rule** to invoice orders automatically. Choose the channels, payment methods and order status, then:
   - **Make and issue the invoice**
   - **Record the payment when the order is paid**, so the sale is booked on the provider's account
   - **Email it to the customer**, if you want that

Check that every payment method you sell with is covered by a rule. Without an invoice, a sale is not in the books and the provider's balance ends up too low.

A rule only covers orders made after it was switched on. Older orders have to be invoiced one at a time ([#326](https://github.com/adirkuhn/commerceos/issues/326)).

## 10. Warehouse and shipping

1. **Warehouses**: add at least one before you import products, because imported stock is put in a warehouse.
2. **Settings ▸ Warehouse ▸ Inventory rules**: stock sync, expiry alerts and the low stock level.
3. **Settings ▸ Warehouse ▸ Fulfillment**: scan each item while picking, or work from a list.
4. Connect MyParcel or PostNL under **Integrations**.
5. **Settings ▸ Warehouse ▸ Shipping**: default provider, sender address and return address.
6. **Shipping setup**: which carrier and provider each shipping method uses.

## 11. Sales channels

Connect these under **Integrations**, then configure each under **Sales Channels**.

| Service | What you need |
|---|---|
| WooCommerce | Approve access from your store, or make a REST API key under WooCommerce ▸ Settings ▸ Advanced ▸ REST API |
| Bol | Credentials from the Bol Retailer API portal, and your EU economic operator ID |
| Stripe | Secret key from Stripe ▸ Developers ▸ API keys |
| Revolut | Merchant API key from Revolut Business |
| WhatsApp | Your own Evolution API server. This is an unofficial gateway, not the WhatsApp Business API |

The Stripe and Revolut connections are for payment links. The Stripe connection also reads Stripe's payout reports, set up on the Stripe account under **Bank** ([bank-and-payouts.md](bank-and-payouts.md)).

When you connect Stripe or Revolut, CommerceOS creates the webhook at the provider with the key and saves its signing secret, so payments are confirmed as they happen. The key needs permission to manage webhooks: in Stripe, a restricted key needs write access to Webhook Endpoints; in Revolut, the key needs the Webhooks permission. Without it, the connect step says so and shows the URL to register by hand, with the signing secret pasted back. For a connection made earlier, open its **Webhook** button under **Integrations** and click **Set up automatically**. This replaces a webhook you registered by hand for the same address.

For WooCommerce, also:

1. Set the store currency and default location, then import products.
2. Check the VAT code linked to each WooCommerce tax class.
3. Set up the webhook secret, so changes arrive at once.
4. Set the sync schedules. Orders are only imported, never sent back.

## 12. Other settings

| Setting | Use |
|---|---|
| Financial ▸ Documents by email | Reads invoices and receipts from an IMAP mailbox into **Incoming**. Use a separate mailbox: mail that was read is marked read and moved. |
| Channels & integrations ▸ Lookups | VAT number check (VIES) and KVK search. KVK needs your own API key. |
| Channels & integrations ▸ Integrations ▸ AI | Used to read purchase documents, for WhatsApp parsing and the assistant. Text from these goes to the provider you choose. |
| Data & import ▸ Custom fields | Extra fields on contacts and documents. |
| Account ▸ Mobile app | Connects a phone with a QR code. |

## Moving from Moneybird

Use **Settings ▸ Data & import ▸ Import from Moneybird**. You need a personal API token from Moneybird.

1. Finish steps 2 and 5 first, and set the start of your books.
2. Run the import. It works in the background, and records that already came in are skipped when you run it again.
3. **Check which account the imported payments are on.** Compare each provider's sales per month with its payouts. Payments can be on the wrong provider, for example after you changed card terminal.
4. Enter the opening balance and check the bank balance against your bank.
5. Only then mark or file VAT returns.

## Final check

- [ ] The set-up checklist is complete
- [ ] Every payment method has a place for its money
- [ ] The opening balance is entered
- [ ] Each bank balance equals the bank's own balance on the same day
- [ ] A test order gets an invoice, with its payment on the right account
- [ ] The next Stripe and Revolut payouts are matched
