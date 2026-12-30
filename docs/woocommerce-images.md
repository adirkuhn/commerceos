# Product images in WooCommerce

CommerceOS sends a product's images to WooCommerce with the product. This page explains which images each WooCommerce product gets, and when they are sent.

## Which images a product gets

How a product with variants goes to WooCommerce is set on the product, with **Sync variants as WooCommerce variations**.

- **Off (the default): each variant is a WooCommerce product of its own.** Such a product shows only its variant's images, never those of the other variants, so a customer does not think they can choose another variant there:
  - A variant with an image picked for it (its image on the variant) gets that one image.
  - A variant without one, or whose image was deleted, gets the product's images that no other variant picked. If every image is picked by another variant, it gets the product's first image.
- **On: one WooCommerce product with a variation per variant.** That product keeps all the product's images.
- **A product with a single variant** keeps all its images, with the variant's picked image first.

Picking or changing a variant's image syncs the whole product, so the other variants' images are updated too.

Images removed by hand in WooCommerce come back at the next sync: change the images in CommerceOS instead.

## Images are sent only when they change

A sync sends a product's images only when they changed in CommerceOS: other images, another order, or another title (alt text). A change of price, stock or text sends no images, and WooCommerce keeps the ones it has.

When images are sent, each one the shop already has goes by its WooCommerce image id, so WooCommerce uses the same file instead of downloading it again. Only an image the shop never had is uploaded. One image shown on several products (variants sent as products of their own) is uploaded once.

- **Products sent before this:** the first sync reads the product's images in WooCommerce and takes over those whose file name is the image's own (also with WordPress's `-1`, `-2`… or `-scaled` at the end). Nothing is uploaded again.
- **An image deleted in WordPress:** WooCommerce refuses its id; it is uploaded once more and its new id kept.
- **All images removed in CommerceOS:** the product's images are removed in WooCommerce too. A product whose images were never sent from CommerceOS (for example one linked to a product already in the shop) keeps its images while it has none in CommerceOS.
- Each shop (connection) has its own image ids.

## Cleaning up old copies

Before this, every sync uploaded every image again, so the WordPress media library may hold several copies of each image (`<name>.webp`, `<name>-1.webp`, `<name>-2.webp`…). CommerceOS never deletes files from the media library, and WooCommerce's API cannot.

1. Install the release, then sync every product once with the command in [Deployment](deploy.md#after-releasing-woocommerce-image-fixes), so each product takes over one copy of each image.
2. In WordPress, remove the copies nothing uses, with a media cleanup plugin that lists unattached files or a WP-CLI script. Check what it lists before you delete: an image can also be used in a post or a page.

## After updating

Products already in the shop get their new images, and take over their image ids, at their next sync. To do it for all at once, see the command in [Deployment](deploy.md#after-releasing-woocommerce-image-fixes).
