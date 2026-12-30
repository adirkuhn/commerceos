package channels

import (
	"context"
	"errors"
	"log"

	"gorm.io/gorm"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// WooImageMemory is what a shop already has of a product's images (#389):
// the shop's image id per media item, and what was last sent to each Woo
// product. Each runs in the caller's tenant transaction.
type WooImageMemory interface {
	ImageIDs(ctx context.Context, connectionID string, mediaIDs []string) (map[string]int, error)
	SaveImageIDs(ctx context.Context, connectionID string, ids map[string]int) error
	ForgetImageIDs(ctx context.Context, connectionID string, mediaIDs []string) error
	// SentImages is the fingerprint last sent to the Woo product; found
	// false when nothing was ever sent from here.
	SentImages(ctx context.Context, connectionID, externalID string) (fingerprint string, found bool, err error)
	SaveSentImages(ctx context.Context, connectionID, externalID, fingerprint string) error
}

//events:none -- sync bookkeeping: which image ids a shop has and what a Woo product was last sent, never a business action; the product's sync records its own sync log

// wooImageClient sends a product's images only when they changed, and
// each by the shop's own id when it has the file, so WooCommerce stops
// downloading every image again on every sync (#389). Everything else
// goes to the shop's client as it is. When the memory cannot be read
// it sends the images by file, as before.
type wooImageClient struct {
	integrationsDomain.WooClient
	db           *gorm.DB
	memory       WooImageMemory
	connectionID string
}

// NewWooImageClient wraps client, the connection's, with memory.
func NewWooImageClient(client integrationsDomain.WooClient, db *gorm.DB, memory WooImageMemory, connectionID string) integrationsDomain.WooClient {
	return &wooImageClient{WooClient: client, db: db, memory: memory, connectionID: connectionID}
}

func (c *wooImageClient) CreateProduct(ctx context.Context, p integrationsDomain.WooProduct) (*integrationsDomain.WooProduct, error) {
	return c.send(ctx, "", p, c.WooClient.CreateProduct)
}

func (c *wooImageClient) CreateVariableProduct(ctx context.Context, p integrationsDomain.WooProduct, attributeName string, attributeValues []string) (*integrationsDomain.WooProduct, error) {
	return c.send(ctx, "", p, func(ctx context.Context, p integrationsDomain.WooProduct) (*integrationsDomain.WooProduct, error) {
		return c.WooClient.CreateVariableProduct(ctx, p, attributeName, attributeValues)
	})
}

func (c *wooImageClient) UpdateProduct(ctx context.Context, externalID string, p integrationsDomain.WooProduct) (*integrationsDomain.WooProduct, error) {
	return c.send(ctx, externalID, p, func(ctx context.Context, p integrationsDomain.WooProduct) (*integrationsDomain.WooProduct, error) {
		return c.WooClient.UpdateProduct(ctx, externalID, p)
	})
}

// send writes p to the Woo product externalID ("" a new one) with only
// what its images need.
func (c *wooImageClient) send(ctx context.Context, externalID string, p integrationsDomain.WooProduct,
	write func(context.Context, integrationsDomain.WooProduct) (*integrationsDomain.WooProduct, error)) (*integrationsDomain.WooProduct, error) {
	fingerprint := integrationsDomain.WooImagesFingerprint(p.Images)
	if externalID != "" {
		before, found, err := c.sentImages(ctx, externalID)
		switch {
		case err != nil:
			log.Printf("wooImages %s/%s: read what was sent: %v", c.connectionID, externalID, err)
		case found && before == fingerprint:
			p.Images, p.ClearImages = nil, false
			return write(ctx, p)
		case len(p.Images) == 0:
			// Remove the shop's images only when they came from here: a
			// product linked to one already in the shop keeps its own.
			p.ClearImages = found && before != ""
		}
	}
	if len(p.Images) > 0 {
		c.withShopIDs(ctx, externalID, p.Images)
	}
	out, err := write(ctx, p)
	// Each refused id is sent by file once; at most one retry per image.
	for range p.Images {
		if !errors.Is(err, integrationsDomain.ErrWooInvalidImageID) {
			break
		}
		if !c.forget(ctx, p.Images, refusedImage(err)) {
			break
		}
		out, err = write(ctx, p)
	}
	if err != nil {
		return nil, err
	}
	c.remember(ctx, out, p, fingerprint)
	return out, nil
}

// withShopIDs sets on images the shop's ids it has for them: stored, or
// for an existing product found among its current images by file name.
func (c *wooImageClient) withShopIDs(ctx context.Context, externalID string, images []integrationsDomain.WooProductImage) {
	mediaIDs := make([]string, 0, len(images))
	for _, img := range images {
		if img.MediaID != "" {
			mediaIDs = append(mediaIDs, img.MediaID)
		}
	}
	var known map[string]int
	err := c.inTenant(ctx, func(ctx context.Context) error {
		var err error
		known, err = c.memory.ImageIDs(ctx, c.connectionID, mediaIDs)
		return err
	})
	if err != nil {
		log.Printf("wooImages %s: read image ids: %v", c.connectionID, err)
		return
	}
	missing := false
	for i := range images {
		if id, ok := known[images[i].MediaID]; ok {
			images[i].ID = id
		} else if images[i].MediaID != "" {
			missing = true
		}
	}
	if missing && externalID != "" {
		c.adopt(ctx, externalID, images)
	}
}

// adopt takes the ids of the product's current images that are uploads
// of images' files, so a product sent before #389 uploads nothing again.
func (c *wooImageClient) adopt(ctx context.Context, externalID string, images []integrationsDomain.WooProductImage) {
	current, err := c.WooClient.GetProduct(ctx, externalID)
	if err != nil {
		log.Printf("wooImages %s/%s: read the shop's images: %v", c.connectionID, externalID, err)
		return
	}
	used := map[int]bool{}
	for _, img := range images {
		used[img.ID] = img.ID != 0
	}
	adopted := map[string]int{}
	for i := range images {
		if images[i].ID != 0 || images[i].MediaID == "" {
			continue
		}
		for _, have := range current.Images {
			if have.ID != 0 && !used[have.ID] && integrationsDomain.WooImageIsFile(have.URL, images[i].URL) {
				images[i].ID, used[have.ID] = have.ID, true
				adopted[images[i].MediaID] = have.ID
				break
			}
		}
	}
	if len(adopted) > 0 {
		c.save(ctx, adopted)
	}
}

// refusedImage is the image id WooCommerce refused in err; 0 unknown.
func refusedImage(err error) int {
	var refused *integrationsDomain.WooInvalidImageError
	if errors.As(err, &refused) {
		return refused.ImageID
	}
	return 0
}

// forget drops the refused image id (every id sent, when the shop did not
// say which) from images and the memory, so it goes by file once and gets
// a new one; false when nothing was sent by id.
func (c *wooImageClient) forget(ctx context.Context, images []integrationsDomain.WooProductImage, refused int) bool {
	var gone []string
	for i := range images {
		if images[i].ID != 0 && (refused == 0 || images[i].ID == refused) {
			gone = append(gone, images[i].MediaID)
			images[i].ID = 0
		}
	}
	if len(gone) == 0 {
		return false
	}
	err := c.inTenant(ctx, func(ctx context.Context) error {
		return c.memory.ForgetImageIDs(ctx, c.connectionID, gone)
	})
	if err != nil {
		log.Printf("wooImages %s: forget refused image ids: %v", c.connectionID, err)
	}
	return true
}

// remember keeps the ids the shop gave the images sent by file, and what
// the product now shows.
func (c *wooImageClient) remember(ctx context.Context, out *integrationsDomain.WooProduct, sent integrationsDomain.WooProduct, fingerprint string) {
	if out == nil || out.ID == "" {
		return
	}
	ids := map[string]int{}
	if len(out.Images) == len(sent.Images) {
		for i, img := range sent.Images {
			if img.ID == 0 && img.MediaID != "" && out.Images[i].ID != 0 {
				ids[img.MediaID] = out.Images[i].ID
			}
		}
	}
	if len(ids) > 0 {
		c.save(ctx, ids)
	}
	if len(sent.Images) == 0 && !sent.ClearImages {
		return // nothing sent: what the shop shows is not known here
	}
	err := c.inTenant(ctx, func(ctx context.Context) error {
		return c.memory.SaveSentImages(ctx, c.connectionID, out.ID, fingerprint)
	})
	if err != nil {
		log.Printf("wooImages %s/%s: keep what was sent: %v", c.connectionID, out.ID, err)
	}
}

func (c *wooImageClient) save(ctx context.Context, ids map[string]int) {
	err := c.inTenant(ctx, func(ctx context.Context) error {
		return c.memory.SaveImageIDs(ctx, c.connectionID, ids)
	})
	if err != nil {
		log.Printf("wooImages %s: keep image ids: %v", c.connectionID, err)
	}
}

func (c *wooImageClient) sentImages(ctx context.Context, externalID string) (string, bool, error) {
	var fingerprint string
	var found bool
	err := c.inTenant(ctx, func(ctx context.Context) error {
		var err error
		fingerprint, found, err = c.memory.SentImages(ctx, c.connectionID, externalID)
		return err
	})
	return fingerprint, found, err
}

func (c *wooImageClient) inTenant(ctx context.Context, fn func(context.Context) error) error {
	return tenant.WithTenant(ctx, c.db, fn)
}
