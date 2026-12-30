package channels

import (
	"context"
	"log"
	"slices"

	"gorm.io/gorm"

	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// WooCategoryMemory is the category last sent to each Woo product (#402).
// Each call runs in the caller's tenant transaction.
type WooCategoryMemory interface {
	// SentCategory is the Woo category id last sent to the product ("" a
	// product sent without one); found false when nothing was recorded.
	SentCategory(ctx context.Context, connectionID, externalID string) (categoryID string, found bool, err error)
	SaveSentCategory(ctx context.Context, connectionID, externalID, categoryID string) error
}

//events:none -- sync bookkeeping: which category a Woo product was last sent, never a business action; the product's sync records its own sync log

// wooCategoryClient keeps the categories a shop added to a product (#402).
// WooCommerce replaces a product's whole category list with the one sent,
// and CommerceOS has one category: sending it on every sync removed the
// shop's own (a "frozen" category for cold delivery, seasonal pages).
// An update now sends categories only when the CommerceOS one changed:
// the shop's current list without the category sent before, with the new
// one. Nothing recorded yet (the first sync after #402), it removes
// nothing. A product's last category is never sent away: WooCommerce
// would give it its default one. Whenever something is not known (the
// category this time, what was sent, the shop's list), the shop's list is
// left as it is.
type wooCategoryClient struct {
	integrationsDomain.WooClient
	db           *gorm.DB
	memory       WooCategoryMemory
	connectionID string
}

// NewWooCategoryClient wraps client, the connection's, with memory.
func NewWooCategoryClient(client integrationsDomain.WooClient, db *gorm.DB, memory WooCategoryMemory, connectionID string) integrationsDomain.WooClient {
	return &wooCategoryClient{WooClient: client, db: db, memory: memory, connectionID: connectionID}
}

func (c *wooCategoryClient) CreateProduct(ctx context.Context, p integrationsDomain.WooProduct) (*integrationsDomain.WooProduct, error) {
	out, err := c.WooClient.CreateProduct(ctx, p)
	if err == nil {
		c.created(ctx, out, p)
	}
	return out, err
}

func (c *wooCategoryClient) CreateVariableProduct(ctx context.Context, p integrationsDomain.WooProduct, attributeName string, attributeValues []string) (*integrationsDomain.WooProduct, error) {
	out, err := c.WooClient.CreateVariableProduct(ctx, p, attributeName, attributeValues)
	if err == nil {
		c.created(ctx, out, p)
	}
	return out, err
}

func (c *wooCategoryClient) UpdateProduct(ctx context.Context, externalID string, p integrationsDomain.WooProduct) (*integrationsDomain.WooProduct, error) {
	list, record, ok := c.categoriesFor(ctx, externalID, p)
	p.Categories = list
	out, err := c.WooClient.UpdateProduct(ctx, externalID, p)
	if err == nil && ok {
		c.save(ctx, externalID, record)
	}
	return out, err
}

// categoriesFor is the list to send to the product externalID (nil: leave
// categories out), and the category to record once it is sent (ok false:
// record nothing).
func (c *wooCategoryClient) categoriesFor(ctx context.Context, externalID string, p integrationsDomain.WooProduct) (list []integrationsDomain.WooProductCategory, record string, ok bool) {
	ours := ourCategory(p)
	if ours == "" && !p.CategoryNone {
		return nil, "", false // not known this time
	}
	before, found, err := c.sent(ctx, externalID)
	if err != nil {
		log.Printf("wooCategories %s/%s: read what was sent: %v", c.connectionID, externalID, err)
		return nil, "", false
	}
	if found && before == ours {
		return nil, "", false // unchanged
	}
	if ours == "" && (!found || before == "") {
		return nil, "", false // none here, none sent: nothing to remove
	}
	current, err := c.WooClient.GetProduct(ctx, externalID)
	if err != nil {
		log.Printf("wooCategories %s/%s: read the shop's categories: %v", c.connectionID, externalID, err)
		return nil, "", false
	}
	have := make([]string, 0, len(current.Categories))
	for _, cat := range current.Categories {
		if cat.ExternalID != "" {
			have = append(have, cat.ExternalID)
		}
	}
	next := make([]string, 0, len(have)+1)
	for _, id := range have {
		if !(found && id == before && before != ours) {
			next = append(next, id)
		}
	}
	if ours != "" && !slices.Contains(next, ours) {
		next = append(next, ours)
	}
	if len(next) == 0 {
		return nil, before, false // the product's last category stays, and stays recorded
	}
	if slices.Equal(next, have) {
		return nil, ours, true // already as it should be
	}
	list = make([]integrationsDomain.WooProductCategory, 0, len(next))
	for _, id := range next {
		list = append(list, integrationsDomain.WooProductCategory{ExternalID: id})
	}
	return list, ours, true
}

// ourCategory is the Woo category id of the CommerceOS category sent with
// p; "" when it has none, or it is not known.
func ourCategory(p integrationsDomain.WooProduct) string {
	if len(p.Categories) == 0 {
		return ""
	}
	return p.Categories[0].ExternalID
}

// created records the category a new product was created with.
func (c *wooCategoryClient) created(ctx context.Context, out *integrationsDomain.WooProduct, p integrationsDomain.WooProduct) {
	if out == nil || out.ID == "" {
		return
	}
	if ours := ourCategory(p); ours != "" || p.CategoryNone {
		c.save(ctx, out.ID, ours)
	}
}

func (c *wooCategoryClient) sent(ctx context.Context, externalID string) (string, bool, error) {
	var categoryID string
	var found bool
	err := tenant.WithTenant(ctx, c.db, func(ctx context.Context) error {
		var err error
		categoryID, found, err = c.memory.SentCategory(ctx, c.connectionID, externalID)
		return err
	})
	return categoryID, found, err
}

func (c *wooCategoryClient) save(ctx context.Context, externalID, categoryID string) {
	err := tenant.WithTenant(ctx, c.db, func(ctx context.Context) error {
		return c.memory.SaveSentCategory(ctx, c.connectionID, externalID, categoryID)
	})
	if err != nil {
		log.Printf("wooCategories %s/%s: keep what was sent: %v", c.connectionID, externalID, err)
	}
}
