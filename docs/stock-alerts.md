# Stock alerts

Your team gets an email when a product runs low or out of stock. Message Center ▸ Templates has two built-in templates, *Product low in stock* and *Product out of stock*, each with its rule in Automations, sent to the **Stock** email recipients in Settings ▸ Notifications plus the rule's extra recipients. Every send is in Message Center ▸ Sent.

## When they go

A product's stock is its total over every SKU and warehouse, the same total as the products list's Low and Out filters.

| Alert | Goes when the stock |
|---|---|
| Low in stock | falls to the product's low stock line or below, still above 0 |
| Out of stock | falls to 0 or less |

The low stock line is the product's own, else the shop's (in Settings). A line of 0 means the product is never low.

- An alert goes once, as the stock crosses the line. While it stays below, nothing more goes.
- It goes again only after the stock went back above that line: restocked above the low line for "low", above 0 for "out".
- A drop straight from normal to 0 sends "out of stock" only. Restocked from 0 to a quantity still under the low line sends nothing.
- Archived products never alert.
- The same change told twice, or a stock sync that changes many products at once, never sends the same alert twice.
- Products already low or out when this was released count as told: they do not all alert at once. A product added since alerts from its second stock change on.

## What the email shows

The product's name, the SKU whose stock changed, its picture, the quantity in stock, the low stock line and a button to open the product. Templates can use `product_name`, `sku`, `image_url`, `quantity`, `threshold` and `product_url`.
