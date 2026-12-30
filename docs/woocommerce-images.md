# Product images in WooCommerce

CommerceOS sends a product's images to WooCommerce with the product. This page explains which images each WooCommerce product gets.

## Which images a product gets

How a product with variants goes to WooCommerce is set on the product, with **Sync variants as WooCommerce variations**.

- **Off (the default): each variant is a WooCommerce product of its own.** Such a product shows only its variant's images, never those of the other variants, so a customer does not think they can choose another variant there:
  - A variant with an image picked for it (its image on the variant) gets that one image.
  - A variant without one, or whose image was deleted, gets the product's images that no other variant picked. If every image is picked by another variant, it gets the product's first image.
- **On: one WooCommerce product with a variation per variant.** That product keeps all the product's images.
- **A product with a single variant** keeps all its images, with the variant's picked image first.

Picking or changing a variant's image syncs the whole product, so the other variants' images are updated too.

Images removed by hand in WooCommerce come back at the next sync: change the images in CommerceOS instead.

## After updating

Products already in the shop get their new images at their next sync. To correct them all at once, see the command in [Deployment](deploy.md#after-releasing-woocommerce-image-fixes).
