# Customer contact preferences

A customer chooses how they are told about their shipments: by email, by WhatsApp, or both. This page explains the choice, when WhatsApp is used, and where changes are kept.

## What the choice covers

| Message | Follows the choice |
|---|---|
| [Parcel messages](parcel-messages.md) (Message Center triggers *Parcel reached a stage* and *Shipment status update*) | Yes |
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

The WhatsApp card in **Integrations** asks the gateway whether the shop's phone is linked, each time the page opens:

- **WhatsApp linked**: messages go out.
- **Waiting for the QR code to be scanned**: open the gateway's QR code and scan it with the shop's phone.
- **WhatsApp not linked**: the phone was unlinked (for example logged out on the phone); the gateway's reason is shown when the admin key below is set. Link it again in the gateway.
- **The gateway refused the instance key**: fix the key in **Credentials**.
- **The gateway does not answer**: the gateway is down or unreachable. Nothing is changed; check again later.

The number can be filled in for you. The gateway tells which number is linked only to its admin key, so add the **Gateway admin key** in the WhatsApp number window (`integrations.connections.whatsapp_gateway_key`). It is stored encrypted and never shown again. Then:

- An empty number is filled with the linked one when someone who may set the number opens the page.
- A number already saved is never replaced on its own. When it differs from the linked one, the card shows both and offers **Use the linked number**.

Without the admin key, the state is still shown and the number is typed by hand.

### The WhatsApp assistant

The assistant answers customers' WhatsApp messages by itself: stock, price and expiry of a product (`STOCK`, `PRICE`, `EXPIRY`, `INFO`), orders through the chat (`ORDER`, `CART`, `CHECKOUT`), and AI parsing when that is on. It is **off** until you switch it on in **Integrations ▸ WhatsApp ▸ WhatsApp assistant** (`integrations.connections.whatsapp_assistant`), for connections made before this switch existed too. The shop's number is usually the one customers write to a person on.

While it is off:

- Customers' messages get no answer. They are saved in the customer's WhatsApp conversation for you to read.
- Confirming a number with a link and `STOP` keep working and answering.
- Shipment messages and other message rules are not affected.

The assistant's answers are in English.

## Stopping WhatsApp

A customer who replies **STOP** (or PARAR, STOPPEN) from their confirmed number gets no more WhatsApp messages; staff can do the same with **Stop WhatsApp** (`contacts.customer_whatsapp.stop`). Shipment updates then go by email. The number is kept, so messages the customer still writes stay theirs, but nothing is sent to it until it is confirmed again.

## Setting the choice

Open the customer and use **Contact preferences ▸ Shipment updates**. Owners and admins can change it; another user needs the rule `contacts.customer_contact_preference.update`.

## Which language messages go in

A message about an order goes in the language that order is in: the one the customer used in the shop, or chose for the order later on its page. The order's language is read again each time the order is imported, so a change in the shop reaches CommerceOS too. When the order has no language, the customer's language is used, then the shop's (**Settings ▸ Localization**). Staff can still pick a language for one message on the packing review screen.

Replies about the customer's WhatsApp number (the confirmation, a link that is no longer valid, a number in use, STOP, the code) and the emails with the WhatsApp link or about a new email address use the first language known:

1. the language of the order the link was asked for with (`order_number`);
2. the language of the customer's latest order that has one;
3. the customer's language;
4. the shop's language.

They are in English only when none of these is known. A message with a token that matches no link is answered in the shop's language, or in the customer's when the number it comes from is a known customer's.

The customer's own language (on the customer, used for invoices and quotes) follows the language of their orders until staff set it by hand: on the customer, with the language action on the customer list, or by remembering a message's language. A language a customer already had before this change counts as set by hand.

## Contact history

**Contact preferences ▸ Contact history** lists every change of a customer's contact preferences: what changed, the value before and after, and when. The values stay in CommerceOS; the event `customers.customer.contact_preference_changed` carries only the choice.

## Changing an email address

A customer's email is changed by a request, so nobody can move someone else's messages to their own inbox:

1. Open the customer and choose **Email address changes ▸ Change email** (`contacts.customer_email_changes.create`). Enter the new address.
2. The new address gets an email with a link (valid 48 hours). The customer opens it and chooses **Confirm**. Opening the link alone does nothing, so a mail scanner that opens links confirms nothing.
3. Staff get a notification *… wants a new email address*. It opens the request's own page, with the old and new address. Choose **Approve** or **Refuse**, with a reason if you like (`contacts.customer_email_changes.approve` / `.refuse`).
4. Approved, the new address becomes the customer's email, the change is in the contact history, and the old address gets an email saying so.

Until a request is approved, the old address stays in use. A new request replaces an open one. A refused, replaced or expired link no longer confirms anything.

**Open orders keep the address they were placed with**, including their shipping labels: the order is the record of that sale. New orders and messages to the customer use the new address.

**An email cannot be removed.** Carriers need it to tell the customer about the parcel, so saving a customer without the email they had is refused. Editing the email in the customer form stays possible for staff, who know the customer; the request is for changes the customer asks for.

## From your shop's own site

A webshop can let a signed-in customer make these choices on the shop's own account page. Its **server** calls the contact API, never the shopper's browser:

1. In **Settings ▸ API keys**, create a key of kind **Server**. Keep it secret, on the shop's server. A storefront key, which may sit in a browser, is refused (`403 API_KEY_SERVER_ONLY`).
2. The server calls, with `Authorization: Bearer <server key>`, naming the customer by the email they sign in with, in the body:

| Call | Does |
|---|---|
| `POST /api/v1/channel/v1/contacts/lookup` `{email}` | how they hear about a shipment, and whether their WhatsApp is confirmed |
| `POST /api/v1/channel/v1/contacts/tracking` `{email, tracking_channel}` | email, whatsapp or both |
| `POST /api/v1/channel/v1/contacts/email-changes` `{email, new_email}` | asks for a new address: confirm link, then staff approve, as above |
| `POST /api/v1/channel/v1/contacts/whatsapp-links` `{email}` | emails the customer a WhatsApp confirmation link (or returns it, below) |
| `POST /api/v1/channel/v1/contacts/whatsapp-stop` `{email}` | stops WhatsApp |

The shop's site must only send the email of the customer signed in there. **No answer says whether CommerceOS knows an email** (except the returned link below): an unknown one reads as a customer who never chose (email, not confirmed), and a change for it is accepted (`202`) and does nothing. The WhatsApp link goes by email to the customer's own address, never in the answer. Changes show in the customer's contact history as made by *customer:shop*. A shop makes at most 120 calls a minute (`429 RATE_LIMITED`). The full contract is `backend/api/channelcontacts/openapi.yaml`.

### One tap to WhatsApp from the shop's own email

A shop's own order email can carry a button that takes the customer straight to WhatsApp, with no second email from CommerceOS. When the button is tapped, the shop's server asks for the link and redirects the customer to it:

`POST /api/v1/channel/v1/contacts/whatsapp-links` `{email, delivery: "return", order_number?, external_order_id?, tracking_channel?}`

- The answer is `200 {"data": {"url": "https://wa.me/…", "expires_at": "…"}}`, with `Cache-Control: no-store`. Nothing is emailed. Opening the link and sending the message confirms the number it is sent from, as above; the link works once, for 24 hours.
- `order_number`, the shop's order number, picks that order's customer when several customers share the email.
- **An order not in CommerceOS yet is fetched from the shop.** The button is usually tapped right after paying, before the scheduled import came by. CommerceOS then reads that one order from the shop and imports it, with the same import the schedule makes (same customer, stock and rules; never a second order), and the link is in the same answer. Only an order with exactly that number is taken. If the shop numbers its orders with a plugin, also send `external_order_id`, the WooCommerce order id, to find it exactly. This needs one enabled order import for the shop (**Settings ▸ Channels & integrations ▸ Integrations**, the store's orders schedule).
- The fetch waits at most about 4 seconds. When the shop is slow or down, the number was already asked for in the last minute, or the shop asked for more than 20 orders that minute, `url` is `null` and the order arrives with the next scheduled import. An import that took longer still finishes on its own.
- `tracking_channel` (`whatsapp` or `both`) switches how the customer hears about shipments, but only once the number is confirmed. The change shows in the contact history as made by *customer:whatsapp*.
- When no customer matches, `url` and `expires_at` are `null`. This tells the shop's server whether an email is a customer's; only a server key can ask. A storefront key is refused (`403 API_KEY_SERVER_ONLY`).
- No WhatsApp connection, or no shop WhatsApp number, is `422` (`CUSTOMER_WHATSAPP_NOT_CONNECTED`, `CUSTOMER_WHATSAPP_SHOP_NUMBER_MISSING`). At most 5 links an hour are made for one customer (`429 CUSTOMER_PHONE_LINK_RATE_LIMITED`).

Keep it safe:

- **Prove the person controls the email.** Whoever sends the message puts their number on that customer. Put a token the shop signed in the button, valid only for that email (and order), or ask the customer to sign in first. Never take the email from a form field.
- **The link is a one-time secret.** Do not log it, store it or put it in the email itself: ask for it when the button is tapped and redirect at once.
- **When the answer is `url: null`, show a "try again" page.** A shop that was too slow to answer, or an email that is not the order's customer's, gives no link. The answer never says which.
