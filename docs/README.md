# CommerceOS documentation

CommerceOS is a back office for a multi-channel shop: orders, stock, buying, shipping, invoices and bookkeeping in one place.

## Using CommerceOS

- [Glossary](glossary.md): SKU, lot, ledger account, provider account, payout, suspense account
- [Configuration](configuration.md): set up a shop, step by step
- [Bank, payouts and balances](bank-and-payouts.md): bank accounts, Stripe and Revolut payouts, and wrong balances
- [Quotes, sales orders and refunds](orders.md): from quote to order, paying refunds back, credit notes
- [Changes while packing](packing-changes.md): refunds, added items, the invoice and the customer message
- [Invoicing past orders](past-order-invoices.md): invoice paid orders from before an order rule, with their payment, in one go
- [Stock alerts](stock-alerts.md): an email to your team when a product runs low or out of stock, once per crossing
- [Document and account emails](document-emails.md): invoices, credit notes, reminders, quotes, order confirmations, sign-in, newsletter, email change and WhatsApp link emails with their Message Center templates, the templates' topics, and a workflow's own text
- [Refund messages](refund-messages.md): one email per refund, full or partial, with the credit note once it is issued
- [Parcel messages](parcel-messages.md): one email or WhatsApp per parcel and stage, from label to delivery
- [Email look](email-look.md): the shop's colour and logo in every built-in customer email
- [Customer contact preferences](customer-contact.md): shipment updates by email or WhatsApp, confirmed numbers, contact history
- [Product images in WooCommerce](woocommerce-images.md): which images and categories each WooCommerce product gets, and what a sync changes

## Bookkeeping

- [Bookkeeping](bookkeeping/README.md): every bookkeeping guide
- [VAT return](bookkeeping/vat-return.md): each period's return, its boxes and their records, filing, corrections, ICP and OSS
- [To classify](bookkeeping/to-classify.md): the suspense account worked down to zero
- [Owners](bookkeeping/owners.md) and [income tax](bookkeeping/income-tax.md): partners, the profit split and the figures for their returns
- [Moneybird import](bookkeeping/moneybird-import.md): bring a Moneybird administration into the books

## Running a server

- [Deployment](deploy.md): install, release and roll back
- [Backup and restore](backup-restore.md): the database, both storage buckets and the encryption secret
- [Troubleshooting](troubleshooting.md): symptom, likely cause, what to do

## Development

- [Project overview](PROJECT_OVERVIEW.md): what exists and how it fits together (a dated snapshot)
- [Storefront architecture](storefront-architecture.md)
- [Events](events.md): every event CommerceOS publishes
- [Translations](i18n.md): how texts are translated
- [Intelligence roadmap](intelligence-roadmap.md)

Guides for the other parts are planned in [#331](https://github.com/adirkuhn/commerceos/issues/331).

## Writing documentation

Pages are Markdown files in `docs/`. The Brazilian Portuguese version of a page has the same name in `docs/pt-BR/`; a page without one shows in English on the website.

The first line of a translation notes the English version it was made from: `<!-- source: … -->`. After updating a translation, run `npm run check` in `docs-site/` and put the value it shows there.

To see the website on your computer, run `npm ci && npm run dev` in `docs-site/`.
