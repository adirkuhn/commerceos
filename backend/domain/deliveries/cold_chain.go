package deliveries

// ColdChain tells which product categories must travel cold: the ones the
// shop marked in its settings, and every category below them.
type ColdChain struct {
	marked  map[string]bool
	parents map[string]string
}

// NewColdChain builds the matcher from the settings (nil: nothing is cold
// chain) and the category tree as child id -> parent id.
func NewColdChain(s *Settings, parents map[string]string) ColdChain {
	marked := map[string]bool{}
	if s != nil {
		for _, id := range s.ColdChainCategoryIDs {
			marked[id] = true
		}
	}
	return ColdChain{marked: marked, parents: parents}
}

// Includes reports whether categoryID, or one of its ancestors, is marked.
func (c ColdChain) Includes(categoryID string) bool {
	seen := map[string]bool{}
	for id := categoryID; id != "" && !seen[id]; id = c.parents[id] {
		if c.marked[id] {
			return true
		}
		seen[id] = true
	}
	return false
}
