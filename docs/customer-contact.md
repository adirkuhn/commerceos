# Customer contact preferences

A customer chooses how they are told about their shipments: by email, by WhatsApp, or both. This page explains the choice, when WhatsApp is used, and where changes are kept.

## What the choice covers

| Message | Follows the choice |
|---|---|
| Shipment status (Message Center trigger *Shipment status*, and the delivery text on WhatsApp) | Yes |
| Order placed, order status, invoice, refund and packing changes | No. They go as their template and rule say, with email always included |

A customer who never chose gets shipment updates by email.

## When WhatsApp is used

WhatsApp goes only when all of these hold:

1. The customer chose **WhatsApp** or **Email and WhatsApp**.
2. They have a WhatsApp number and it is **confirmed**: they showed the number is theirs.
3. The shop's WhatsApp connection is set up.
4. The rule's template has a WhatsApp text.

If WhatsApp cannot go, the customer is emailed instead, so nobody is left without the message. When a customer chose WhatsApp only and the message went there, the email is listed as skipped in **Message Center ▸ Sent**, with that reason.

A number that is not confirmed is never used for any message, shipment update or not.

### Which numbers are confirmed

- A customer who wrote to the shop on WhatsApp has that number confirmed. These customers get shipment updates by email and WhatsApp until they choose otherwise. That includes customers who already had a number before this feature: nothing changes for them.
- A number from a webshop order or a billing address is not a WhatsApp number and is not used.
- A number staff confirm with the customer, by link or by code (below).

## Confirming a WhatsApp number

Open the customer: **Contact preferences** offers two ways. Owners and admins can use both; another user needs `contacts.customer_whatsapp_verifications.create` (and `.confirm` for a code).

**By WhatsApp link** (the easy way). CommerceOS makes a link; send it to the customer by email or chat, or open it on their phone. It opens WhatsApp with a short message to the shop, like `CONFIRM-K7QM2XPA`. When the customer sends it, the number it comes from becomes their confirmed number and they get a thank-you reply. Nobody types anything. A link works once, for 24 hours.

**By code** (on the phone with the customer). Enter their number with its country code (`+31 6 12345678`) and choose **Send code**. The customer gets a six-digit code on WhatsApp and reads it to you. A code is valid 10 minutes and takes 5 tries. At most 3 codes an hour go to one number, and 5 for one customer.

Either way, a number that already belongs to another customer is refused: if they are one person, merge the two customers. Each confirmation is in the contact history.

### Setting up: the shop's WhatsApp number

Links need the shop's own WhatsApp number, the one customers write to. Set it in **Integrations ▸ WhatsApp ▸ WhatsApp number** (`integrations.connections.whatsapp_number`). Codes need only a working WhatsApp connection.

## Stopping WhatsApp

A customer who replies **STOP** (or PARAR, STOPPEN) from their confirmed number gets no more WhatsApp messages; staff can do the same with **Stop WhatsApp** (`contacts.customer_whatsapp.stop`). Shipment updates then go by email. The number is kept, so messages the customer still writes stay theirs, but nothing is sent to it until it is confirmed again.

## Setting the choice

Open the customer and use **Contact preferences ▸ Shipment updates**. Owners and admins can change it; another user needs the rule `contacts.customer_contact_preference.update`.

## Contact history

**Contact preferences ▸ Contact history** lists every change of a customer's contact preferences: what changed, the value before and after, and when. The values stay in CommerceOS; the event `customers.customer.contact_preference_changed` carries only the choice.

## Still to come

Issue [#344](https://github.com/adirkuhn/commerceos/issues/344) adds, in later steps:

- changing an email address as a request that the customer confirms and staff approve
- an API for a webshop's server to read and change these
