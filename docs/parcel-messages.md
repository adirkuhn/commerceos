# Parcel messages

The customer hears about their parcel at each stage of its journey, once per parcel and stage, by email or WhatsApp as they chose ([Customer contact preferences](customer-contact.md)). Each message has the carrier, the barcode and the tracking link.

## The messages

Message Center ▸ Templates has one built-in template per stage, each with its rule in Automations (trigger *Parcel reached a stage*):

| Stage | Carrier status | Rule at the start |
|---|---|---|
| Shipping label created | label made (1, 2) | off: the carrier usually has the parcel within hours |
| Order shipped (with the carrier) | handed over, sorting, customs (3, 4, 6) | on |
| Out for delivery | delivery today (5) | on |
| Ready at the pickup point | at a pickup point (8, 19) | on |
| Order delivered | delivered, picked up (7, 9) | on |
| Delivery problem | sent back to the shop (10, 11) | on |

The carrier's raw status decides the stage. A parcel at a pickup point says "delivered" as its main status, but gets the pickup message, and "Order delivered" once it is picked up.

The words come in English, Dutch and Portuguese (Brazil); a message goes in the language of its order, else the customer's (see [Which language messages go in](customer-contact.md#which-language-messages-go-in)). Change the words or switch a rule off as with any template.

## Never twice, never backwards

- One message per parcel and stage. A repeated carrier webhook, the hourly check with the carrier, or a refresh never sends it again.
- A stage that comes before one already told sends nothing: no "with the carrier" after "delivered".
- When the hourly check finds the parcel moved on several stages, only the newest is told.
- An order with two parcels gets each parcel's messages, each with its own barcode and link.
- Parcels already on their way when this was switched on count their current stage as told.

## WooCommerce and Bol orders

A sales channel that tells its customers about the parcel itself is left out, so nobody hears it twice:

- **Bol** orders never get these messages: Bol tells its customers.
- **WooCommerce** orders get them only when you switch on Message Center ▸ Automations ▸ *Messages for WooCommerce orders* ▸ *Send the parcel messages for WooCommerce orders too*. It starts off, so a shop keeps today's behaviour until it chooses.

The rules show this as the condition *channel_tells_customer = false*.

## What changed

Before, only "Order shipped" was a default (by email only), and a fixed English WhatsApp text went on delivery, with another on every order status change. Those fixed texts are gone; WhatsApp messages now come from these templates, in the customer's language, and only to a customer who chose WhatsApp and confirmed their number. An unchanged "Order shipped" rule was moved to the new trigger.
