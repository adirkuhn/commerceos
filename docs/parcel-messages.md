# Parcel messages

The customer hears about their parcel at each stage of its journey, once per parcel and stage, by email or WhatsApp as they chose ([Customer contact preferences](customer-contact.md)). Each message has the carrier, the barcode and the tracking link, and the emails wear the shop's [email look](email-look.md).

## The messages

Message Center ▸ Templates has one built-in template per stage, each with its rule in Automations (trigger *Parcel reached a stage*):

| Stage | Carrier status | Rule at the start |
|---|---|---|
| Shipping label created | label made (1, 2) | off: the carrier usually has the parcel within hours |
| Order shipped (with the carrier) | handed over, sorting, customs (3, 4, 6) | on |
| Out for delivery | out for delivery (5), by carrier: see below | on |
| Ready at the pickup point | at a pickup point (8, 19) | on |
| Order delivered | delivered, picked up (7, 9) | on |
| Delivery problem | sent back to the shop (10, 11) | on |

The carrier's raw status decides the stage. A parcel at a pickup point says "delivered" as its main status, but gets the pickup message, and "Order delivered" once it is picked up.

### Out for delivery, by carrier

Status 5 ("enroute - distribution") does not mean the same for every carrier, so the carrier's own event code decides:

| Carrier | "Out for delivery" at status 5 | Not at status 5 |
|---|---|---|
| PostNL | the driver is on the way (`J05`), and a status without a code (the direct PostNL connection) | a missed delivery (`K70`) |
| DPD | out for delivery (`03`) | on its way after collection (`05`), between depots, a failed attempt, back at the depot |
| any other carrier | never, until its codes are known | — |

DPD reaches status 5 on the evening it collects the parcel, a day or more before it delivers. MyParcel sends no webhook for DPD's `03`, so a DPD parcel gets "Out for delivery" only when its status is read at that moment; otherwise its customer hears "Order shipped" and then "Order delivered". A status 5 that is not out for delivery is not recorded as told, so a later one still sends the message.

The message says "today" only when the carrier's expected delivery time (below) is today; otherwise it says the parcel is out for delivery and names no day.

The words come in English, Dutch and Portuguese (Brazil); a message goes in the language of its order, else the customer's (see [Which language messages go in](customer-contact.md#which-language-messages-go-in)). Change the words or switch a rule off as with any template.

## Expected delivery time

When the carrier knows when it expects to deliver, "Out for delivery" and "Order shipped" say it, by email and WhatsApp: *Expected between 17:15 and 19:45*, or *Expected on Tuesday 19 February between 17:15 and 19:45* when it is not today. It is called expected, never guaranteed.

- CommerceOS asks MyParcel for it with every status (`extra_info=delivery_moment`) and keeps the last window it got on the shipment (start, end, type and time zone, in `shipments.delivery_window_*`). A later status without a window keeps the last one. A missing or malformed window is no window, never an error; if MyParcel refuses the question, the status is read again without it, and the message goes without a time.
- The times are the delivery address's: the time zone MyParcel gives with the window decides the times, whether it is today, and whether it has ended — not the shop's or the server's.
- A window that has ended is left out, and the sentence never shows in "Ready at the pickup point", "Order delivered" or "Delivery problem". Without a window the messages read exactly as before: no empty sentence or line.
- A changed window sends no second message: each stage is still told once. The change is recorded as `shipping.shipment.delivery_window_changed`.
- The order's shipment shows the window (*Expected delivery: Wednesday 15 July, 17:15–19:45*), and the template editor's preview has sample times.
- Your own templates can use the variables `delivery_date` (written out in the message's language, empty when today), `delivery_from`, `delivery_until` and `delivery_today` (true only when the window is today: put any "today" in a section for it, as in the second example below). All three are empty when no window is known, it has ended, or the stage is not one of the two above, so put the sentence in a section that shows only with a time:

  ```text
  {{#delivery_from}}Expected between {{delivery_from}} and {{delivery_until}}.{{/delivery_from}}
  {{#delivery_today}}Your order arrives today.{{/delivery_today}}{{^delivery_today}}Your order is out for delivery.{{/delivery_today}}
  ```

Not every carrier fills it in, and not from the same status: check a real PostNL parcel's `shipments.delivery_window_start` after it goes out.

Templates you never edited get the new sentence by themselves, and the "Out for delivery" words that say "today" only with a window for today; edited ones keep their words.

## Pickup point

When a parcel goes to a pickup point, "Ready at the pickup point" names it, by email and WhatsApp: the point's name and address, and in the email a link to a map.

- CommerceOS takes the point from the carrier's answer at status 8, only when it has a street, postal code and city. A sorting centre or a depot (the carrier names them with no address) is never shown as the pickup point.
- PostNL gives it after a failed delivery. DPD gives no address, so a DPD message keeps the tracking link, which shows where.
- The point is kept on the shipment (`shipments.pickup_point_*`), shown on the order's shipment, and recorded as `shipping.shipment.pickup_point_changed`.
- Without a point the message reads as before: no empty line or heading.
- Your own templates can use `pickup_name`, `pickup_address` (on one line) and `pickup_map_url`, all empty when the point is unknown or the stage is another one:

  ```text
  {{#pickup_name}}{{pickup_name}}, {{pickup_address}}{{/pickup_name}}
  ```

Templates you never edited get the point by themselves; edited ones keep their words.

## Carrier history on the order

The order's shipment shows the parcel's history as the carrier tells it, newest first: what happened, where when the carrier says, and when, in your time. The events PostNL and DPD send are translated; any other shows the carrier's own (Dutch) words.

- Every status read keeps the carrier's events, each once (the same code at the same time is the same event).
- The carrier sends no notice for events that keep the status (DPD's *out for delivery* comes under the same status as *on its way*). So opening the shipment asks the carrier first, at most once every 2 minutes, and not again for a parcel delivered and read since. What it finds counts as a status read: a new status, or DPD's *out for delivery*, sends its message.
- The carrier failing never stops the page: it shows what is stored.
- The emails do not carry the history: it is soon out of date. They keep the tracking link.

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
