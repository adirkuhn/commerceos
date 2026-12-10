package settings

import (
	"context"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

// Module is a part of CommerceOS a shop can turn on or off. Every module
// is optional; some build on others (Requires).
type Module string

const (
	ModuleContacts  Module = "contacts"
	ModuleSales     Module = "sales"
	ModuleCatalog   Module = "catalog"
	ModuleWarehouse Module = "warehouse"
	ModuleChannels  Module = "channels"
	ModuleBuying    Module = "buying"
	ModuleMarketing Module = "marketing"
	ModuleReports   Module = "reports"
	ModuleAssistant Module = "assistant"
	ModuleInvoices  Module = "invoices"
	ModuleFinancial Module = "financial"
	// ModuleDeliveries is the shop's own deliveries: the day's delivery
	// list, couriers and what they are paid.
	ModuleDeliveries Module = "deliveries"
	// ModuleShipping groups every shipping integration: providers, carriers
	// and which shop shipping method goes with which carrier and providers.
	ModuleShipping Module = "shipping"
)

var (
	ErrUnknownModule        = errs.New("MODULE_UNKNOWN", "unknown module")
	ErrModuleRequirementOff = errs.New("MODULE_REQUIREMENT_OFF", "turn on the modules this one builds on first")
	ErrModuleInUse          = errs.New("MODULE_IN_USE", "another module that is on builds on this one")
)

// ModuleDefinition is what CommerceOS knows about a module.
type ModuleDefinition struct {
	ID Module
	// DefaultOn is the state of a shop that never chose.
	DefaultOn bool
	// Requires are the modules this one builds on.
	Requires []Module
}

// The modules in menu order, with what each builds on. AI, invoices,
// financial and deliveries are off until a shop turns them on; the rest start on, as
// every shop had them before modules could be turned off.
var catalog = []ModuleDefinition{
	{ID: ModuleContacts, DefaultOn: true},
	{ID: ModuleCatalog, DefaultOn: true},
	{ID: ModuleSales, DefaultOn: true, Requires: []Module{ModuleContacts, ModuleCatalog}},
	{ID: ModuleInvoices, Requires: []Module{ModuleContacts}},
	{ID: ModuleChannels, DefaultOn: true, Requires: []Module{ModuleSales}},
	{ID: ModuleWarehouse, DefaultOn: true, Requires: []Module{ModuleSales}},
	{ID: ModuleBuying, DefaultOn: true, Requires: []Module{ModuleWarehouse, ModuleContacts}},
	{ID: ModuleShipping, Requires: []Module{ModuleWarehouse}},
	{ID: ModuleDeliveries, Requires: []Module{ModuleShipping}},
	{ID: ModuleFinancial, Requires: []Module{ModuleInvoices}},
	{ID: ModuleMarketing, DefaultOn: true, Requires: []Module{ModuleSales}},
	{ID: ModuleReports, DefaultOn: true, Requires: []Module{ModuleSales}},
	{ID: ModuleAssistant},
}

// Modules lists every module in menu order.
func Modules() []ModuleDefinition { return append([]ModuleDefinition(nil), catalog...) }

// ModuleInfo describes one module; the zero value for an unknown one.
func ModuleInfo(id Module) ModuleDefinition {
	for _, d := range catalog {
		if d.ID == id {
			return d
		}
	}
	return ModuleDefinition{}
}

// ParseModule validates a module id.
func ParseModule(s string) (Module, error) {
	if ModuleInfo(Module(s)).ID == "" {
		return "", ErrUnknownModule
	}
	return Module(s), nil
}

// ModuleState is a module as one shop has it.
type ModuleState struct {
	ModuleDefinition
	Enabled bool
}

// ModuleSet is a shop's modules: its saved choices over the defaults.
type ModuleSet struct {
	chosen map[Module]bool
}

// NewModuleSet builds the set from the shop's saved choices; a module
// without a choice takes its default.
func NewModuleSet(saved map[Module]bool) ModuleSet {
	chosen := map[Module]bool{}
	for id, on := range saved {
		chosen[id] = on
	}
	return ModuleSet{chosen: chosen}
}

// Enabled says whether the module is on: chosen (or on by default) and
// everything it builds on is on too.
func (s ModuleSet) Enabled(id Module) bool {
	d := ModuleInfo(id)
	if d.ID == "" {
		return false
	}
	on, ok := s.chosen[id]
	if !ok {
		on = d.DefaultOn
	}
	if !on {
		return false
	}
	for _, r := range d.Requires {
		if !s.Enabled(r) {
			return false
		}
	}
	return true
}

// Change turns a module on or off, refusing what would leave the shop in
// a state that does not hold together.
func (s *ModuleSet) Change(id Module, enabled bool) error {
	d := ModuleInfo(id)
	if d.ID == "" {
		return ErrUnknownModule
	}
	if enabled {
		for _, r := range d.Requires {
			if !s.Enabled(r) {
				return ErrModuleRequirementOff
			}
		}
	} else {
		for _, other := range catalog {
			if other.ID != id && s.Enabled(other.ID) && requires(other, id) {
				return ErrModuleInUse
			}
		}
	}
	s.chosen[id] = enabled
	return nil
}

// List is every module with its state, in menu order.
func (s ModuleSet) List() []ModuleState {
	out := make([]ModuleState, 0, len(catalog))
	for _, d := range catalog {
		out = append(out, ModuleState{ModuleDefinition: d, Enabled: s.Enabled(d.ID)})
	}
	return out
}

// NeededBy lists the modules that build on id, in menu order.
func NeededBy(id Module) []Module {
	var out []Module
	for _, d := range catalog {
		if requires(d, id) {
			out = append(out, d.ID)
		}
	}
	return out
}

func requires(d ModuleDefinition, id Module) bool {
	for _, r := range d.Requires {
		if r == id {
			return true
		}
	}
	return false
}

// ModuleRepository stores a shop's choices, scoped to the tenant in ctx
// by RLS. A module without a row takes its default.
type ModuleRepository interface {
	Choices(ctx context.Context) (map[Module]bool, error)
	SetChoice(ctx context.Context, id Module, enabled bool, at time.Time) error
}
