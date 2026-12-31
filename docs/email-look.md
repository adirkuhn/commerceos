# Email look

One main colour and one logo for every built-in customer email (order confirmation, status updates, the [parcel messages](parcel-messages.md), refunds, packing changes, the [document emails](document-emails.md)), in every language. Message Center ▸ *Email look* (`/message-center/look`).

## Colour

The header and the buttons take the main colour. Write it as `#rrggbb` (or pick it); anything else is refused. The text on it turns white or dark, whichever reads better (WCAG contrast). *Use the built-in colour* goes back to the dark grey `#1f2937`. The button of the quote email ([answer a quote online](orders.md)) takes the colour too.

## Logo

A PNG or JPG, at most 1 MB: several mail programs do not show WebP or SVG. CommerceOS stores it and the emails use only the address it gave; it sits next to the shop's name at a fixed height (40 px), with the name as its alt text. Without a logo the header shows only the name, as before. Uploading saves it straight away; *Remove the logo* takes it away.

## Preview

The section previews the built-in "Out for delivery" email in the shop's language, with sample data, the colour you are trying (before you save it) and the saved logo.

## Templates

- Without a colour or a logo the emails are exactly as before, byte for byte.
- Choosing them writes no template: a template you never edited keeps counting as unedited and keeps getting better built-in words. The built-in layout reads the look as the variables `brand_color`, `brand_text_color` and `store_logo_url`; your own templates can use them too.
- A template you edited keeps its own look (it was written with the fixed colour). Use *Reset to default* on it to take the shop's look, or put the variables in it.
- Templates made in the visual editor and the staff stock emails keep their own look for now.

Each change is recorded as `messagecenter.email_look.updated`.
