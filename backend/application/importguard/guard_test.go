// Package importguard_test keeps every import-like path that stores a
// record honest: before it creates a bank transaction, customer,
// supplier, incoming document, sales invoice, payment, product, ledger
// account or sales order, it must look for the one stored already
// (from any source) through that record's finder. The test lists every
// such create reached from the import packages and fails on one that is
// not in the allowlist below, saying which finder it should go through.
package importguard_test

import (
	"go/ast"
	"go/types"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/packages"
)

const module = "github.com/adirkuhn/commerceos/"

// entities are the records a second source must not store twice.
var entities = map[string]string{
	"domain/banking.Transaction": "bank transaction",
	"domain/customers.Customer":  "customer",
	"domain/suppliers.Supplier":  "supplier",
	"domain/incoming.Document":   "incoming document",
	"domain/incoming.Payment":    "incoming payment",
	"domain/invoices.Invoice":    "sales invoice",
	"domain/invoices.Payment":    "invoice payment",
	"domain/pms.Product":         "product",
	"domain/pms.Variant":         "product",
	"domain/pms.SKU":             "product",
	"domain/ledger.Account":      "ledger account",
	"domain/oms.SalesOrder":      "sales order",
}

// storeName: a function taking one of the entities that stores it.
var storeName = regexp.MustCompile(`^(Create|Add|Insert)`)

// importScope are the import-like code paths: a source bringing records
// in from elsewhere (a file, a bank, a shop, a marketplace, a till, a
// mailbox, the books) or making them from another record (an order, a
// purchase order, a bank match). A whole package, or "dir/file.go".
var importScope = []string{
	"application/mbimport",
	"infrastructure/mbimporttargets",
	"application/channels/import_woo_customers.go",
	"application/channels/import_woo_orders.go",
	"application/channels/import_woo_orders_create.go",
	"application/channels/import_woo_orders_customer.go",
	"application/channels/import_woo_products.go",
	"application/channels/import_bol_orders.go",
	"application/oms/receive_pos_sales_order.go",
	"application/emailin",
	"application/incoming/email.go",
	"application/incoming/dedupe.go",
	"application/incoming/reading.go",
	"application/banking/connections.go",
	"application/banking/dedupe.go",
	"application/banking/service.go",
	"application/banking/match.go",
	"application/banking/proposals.go",
	"application/banking/batches.go",
	"application/banking/payout.go",
	"application/procurement/upload_invoice.go",
	"application/procurement/create_product_and_link_line_item.go",
	"application/procurement/create_supplier_and_assign_to_purchase_order.go",
	"application/orderrules",
	"application/invoices/order_link.go",
}

// importNamed: a file or package named for an import (import_*.go,
// *_import.go, a package with "import" in its name) is in scope even
// when it is new.
var importNamed = regexp.MustCompile(`(^|/)import_[^/]*\.go$|_import\.go$|^(application|infrastructure)/[^/]*import[^/]*/[^/]*\.go$`)

func inScope(rel string) bool {
	if importNamed.MatchString(rel) && !strings.Contains(rel, "/importguard/") {
		return true
	}
	for _, s := range importScope {
		if rel == s || strings.HasPrefix(rel, s+"/") && !strings.Contains(strings.TrimPrefix(rel, s+"/"), "/") {
			return true
		}
	}
	return false
}

type site struct{ key, entities string }

func TestImportPathsCreateThroughTheirFinder(t *testing.T) {
	if testing.Short() {
		t.Skip("type-checks the application")
	}
	pkgs, err := packages.Load(&packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo,
		Dir:  filepath.Join("..", ".."),
	}, "./application/...", "./infrastructure/...")
	require.NoError(t, err)
	var loadErrs []string
	packages.Visit(pkgs, nil, func(p *packages.Package) {
		for _, e := range p.Errors {
			loadErrs = append(loadErrs, e.Error())
		}
	})
	require.Empty(t, loadErrs)

	// targets: functions that store an entity, by full name, with what
	// they store; then, to a fixed point, every function calling one and
	// every interface method a target implements.
	targets := map[string]map[string]bool{}
	add := func(name string, ents map[string]bool) bool {
		have := targets[name]
		if have == nil {
			have = map[string]bool{}
			targets[name] = have
		}
		grew := false
		for e := range ents {
			if !have[e] {
				have[e], grew = true, true
			}
		}
		return grew
	}
	type fn struct {
		obj  *types.Func
		decl *ast.FuncDecl
		pkg  *packages.Package
		file string
	}
	var fns []fn
	var ifaces []*types.Named
	var concrete []*types.Named
	seenFunc := map[*types.Func]bool{}
	consider := func(f *types.Func) {
		if seenFunc[f] {
			return
		}
		seenFunc[f] = true
		if !storeName.MatchString(f.Name()) {
			return
		}
		sig := f.Type().(*types.Signature)
		ents := map[string]bool{}
		for i := 0; i < sig.Params().Len(); i++ {
			if e := entityOf(sig.Params().At(i).Type()); e != "" {
				ents[e] = true
			}
		}
		if len(ents) > 0 {
			add(f.FullName(), ents)
		}
	}
	for _, p := range pkgs {
		for _, name := range p.Types.Scope().Names() {
			tn, ok := p.Types.Scope().Lookup(name).(*types.TypeName)
			if !ok {
				continue
			}
			named, ok := tn.Type().(*types.Named)
			if !ok {
				continue
			}
			if iface, ok := named.Underlying().(*types.Interface); ok {
				ifaces = append(ifaces, named)
				for i := 0; i < iface.NumMethods(); i++ {
					consider(iface.Method(i))
				}
			} else {
				concrete = append(concrete, named)
			}
		}
		for _, f := range p.Syntax {
			for _, d := range f.Decls {
				fd, ok := d.(*ast.FuncDecl)
				if !ok || fd.Body == nil {
					continue
				}
				obj, ok := p.TypesInfo.Defs[fd.Name].(*types.Func)
				if !ok {
					continue
				}
				consider(obj)
				fns = append(fns, fn{obj: obj, decl: fd, pkg: p, file: p.Fset.Position(f.Pos()).Filename})
			}
		}
	}
	// Interfaces of the domain ports the application calls through.
	for _, p := range pkgs {
		for _, imp := range p.Types.Imports() {
			if !strings.HasPrefix(imp.Path(), module+"domain/") {
				continue
			}
			for _, name := range imp.Scope().Names() {
				if tn, ok := imp.Scope().Lookup(name).(*types.TypeName); ok {
					if named, ok := tn.Type().(*types.Named); ok {
						if iface, ok := named.Underlying().(*types.Interface); ok {
							ifaces = append(ifaces, named)
							for i := 0; i < iface.NumMethods(); i++ {
								consider(iface.Method(i))
							}
						}
					}
				}
			}
		}
	}

	callee := func(p *packages.Package, call *ast.CallExpr) *types.Func {
		var id *ast.Ident
		switch f := ast.Unparen(call.Fun).(type) {
		case *ast.Ident:
			id = f
		case *ast.SelectorExpr:
			id = f.Sel
		default:
			return nil
		}
		if f, ok := p.TypesInfo.Uses[id].(*types.Func); ok {
			return f.Origin()
		}
		return nil
	}
	// The call graph, once: who calls whom (by full name), and which
	// methods implement each interface method.
	callers := map[string][]string{}
	var inline []*types.Interface
	for _, f := range fns {
		from := f.obj.FullName()
		ast.Inspect(f.decl.Body, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				if c := callee(f.pkg, call); c != nil {
					callers[c.FullName()] = append(callers[c.FullName()], from)
					// A port declared in place (a struct field's own
					// interface) is reached through its implementations too.
					if recv := c.Type().(*types.Signature).Recv(); recv != nil {
						if iface, ok := recv.Type().Underlying().(*types.Interface); ok {
							if _, named := recv.Type().(*types.Named); !named {
								inline = append(inline, iface)
							}
						}
					}
				}
			}
			return true
		})
	}
	methodsOf := map[string][]*types.Named{}
	for _, c := range concrete {
		ptr := types.NewPointer(c)
		ms := types.NewMethodSet(ptr)
		for i := 0; i < ms.Len(); i++ {
			methodsOf[ms.At(i).Obj().Name()] = append(methodsOf[ms.At(i).Obj().Name()], c)
		}
	}
	all := inline
	for _, it := range ifaces {
		all = append(all, it.Underlying().(*types.Interface))
	}
	for _, iface := range all {
		if iface.NumMethods() == 0 {
			continue
		}
		for _, c := range methodsOf[iface.Method(0).Name()] {
			ptr := types.NewPointer(c)
			if !types.Implements(ptr, iface) {
				continue
			}
			for i := 0; i < iface.NumMethods(); i++ {
				m := iface.Method(i)
				obj, _, _ := types.LookupFieldOrMethod(ptr, true, m.Pkg(), m.Name())
				if impl, ok := obj.(*types.Func); ok {
					// The interface method is reached through the implementation.
					callers[impl.FullName()] = append(callers[impl.FullName()], m.FullName())
				}
			}
		}
	}
	queue := make([]string, 0, len(targets))
	for name := range targets {
		queue = append(queue, name)
	}
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		for _, from := range callers[name] {
			if add(from, targets[name]) {
				queue = append(queue, from)
			}
		}
	}

	// Sites: in the import scope, each call that stores an entity and
	// leaves the caller's package (or is the store itself).
	var found []site
	seen := map[string]bool{}
	for _, f := range fns {
		rel := relPath(f.file)
		if !inScope(rel) {
			continue
		}
		ast.Inspect(f.decl.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			c := callee(f.pkg, call)
			if c == nil || targets[c.FullName()] == nil {
				return true
			}
			// Within the caller's package only a port (an interface method)
			// or the store itself counts: helpers on the way are one site.
			if c.Pkg() == f.obj.Pkg() && !isPort(c) && !isStore(c) {
				return true
			}
			key := rel + ": " + shortName(f.obj) + " -> " + shortName(c)
			if !seen[key] {
				seen[key] = true
				found = append(found, site{key: key, entities: joinSet(targets[c.FullName()])})
			}
			return true
		})
	}
	sort.Slice(found, func(i, j int) bool { return found[i].key < found[j].key })

	var keys []string
	for _, s := range found {
		keys = append(keys, s.key)
		if _, ok := checked[s.key]; !ok {
			assert.Fail(t, "an import path stores without a finder",
				"%s stores a %s. Look for the one stored already first (banking.TransactionFinder, parties.Finder, incoming/invoices FindExisting, paydedupe, pms SKUFinder, sales order origins, mbimport.MatchAccount), then add it to checked in this file with the finder it goes through.",
				s.key, s.entities)
		}
	}
	for k := range checked {
		assert.True(t, slices.Contains(keys, k), "%s is no longer a create site: remove it from checked", k)
	}
}

// isPort: c is an interface method, so another package may implement it.
func isPort(c *types.Func) bool {
	recv := c.Type().(*types.Signature).Recv()
	if recv == nil {
		return false
	}
	_, ok := recv.Type().Underlying().(*types.Interface)
	return ok
}

// isStore: c stores an entity itself (a repository or port method).
func isStore(c *types.Func) bool {
	if !storeName.MatchString(c.Name()) {
		return false
	}
	sig := c.Type().(*types.Signature)
	for i := 0; i < sig.Params().Len(); i++ {
		if entityOf(sig.Params().At(i).Type()) != "" {
			return true
		}
	}
	return false
}

func entityOf(t types.Type) string {
	for {
		switch u := t.(type) {
		case *types.Pointer:
			t = u.Elem()
			continue
		case *types.Slice:
			t = u.Elem()
			continue
		}
		break
	}
	named, ok := t.(*types.Named)
	if !ok || named.Obj().Pkg() == nil {
		return ""
	}
	return entities[strings.TrimPrefix(named.Obj().Pkg().Path(), module)+"."+named.Obj().Name()]
}

func shortName(f *types.Func) string {
	pkg := strings.TrimPrefix(f.Pkg().Path(), module)
	if recv := f.Type().(*types.Signature).Recv(); recv != nil {
		rt := recv.Type()
		if p, ok := rt.(*types.Pointer); ok {
			rt = p.Elem()
		}
		if n, ok := rt.(*types.Named); ok {
			return pkg + "." + n.Obj().Name() + "." + f.Name()
		}
	}
	return pkg + "." + f.Name()
}

func joinSet(s map[string]bool) string {
	var out []string
	for k := range s {
		out = append(out, k)
	}
	sort.Strings(out)
	return strings.Join(out, ", ")
}

func relPath(file string) string {
	file = filepath.ToSlash(file)
	for _, root := range []string{"/application/", "/infrastructure/"} {
		if i := strings.LastIndex(file, "/backend"+root); i >= 0 {
			return file[i+len("/backend/"):]
		}
	}
	return file
}

// checked are the create sites of the import paths, each with the finder
// it goes through before it stores (or why it needs none). Keep it
// explicit: a new site fails the test until it is added here.
var checked = map[string]string{
	"application/banking/dedupe.go: application/banking.Service.store -> domain/banking.Repository.AddImported":                                                                                                           "statement files and live connections: KnownKeys (own key) then TransactionFinder (other feeds) before adding",
	"application/banking/match.go: application/banking.Service.payIncoming -> application/banking.IncomingPayments.AddPaymentInTx":                                                                                        "bank matching: waitingFor books a supplier payment waiting for its transaction instead of adding one",
	"application/banking/match.go: application/banking.Service.payInvoice -> application/banking.InvoicePayments.AddPaymentInTx":                                                                                          "bank matching: waitingFor books an invoice payment waiting for its transaction instead of adding one",
	"application/banking/payout.go: application/banking.Service.bookFee -> domain/banking.Repository.CreateTransaction":                                                                                                   "a payout's fee row, made once per payout (ErrPayoutAlreadyBooked); not a record another source brings",
	"application/banking/service.go: application/banking.Service.CreateTransaction -> domain/banking.Repository.CreateTransaction":                                                                                        "a row typed in by hand; the bookkeeping import reaches it only through Targets.RecordTransaction, after ExistingTransactions",
	"application/channels/import_bol_orders.go: application/channels.ImportBolOrdersUseCase.createOne -> domain/oms.SalesOrderRepository.Create":                                                                          "findImportedOrder (sales_order_origins: connection + external order id), unique index as backstop",
	"application/channels/import_missing_woo_order.go: application/channels.ImportMissingWooOrderUseCase.importOne -> application/channels.byNumberImporter.ExecuteByNumber":                                              "ImportWooOrdersUseCase.ExecuteByNumber, the scheduled import's importOne: findImportedOrder (sales_order_origins), FindByWooCustomerID / FindByEmail under the buyer's email lock, then parties.Finder",
	"application/channels/import_woo_customers.go: application/channels.ImportWooCustomersUseCase.createOne -> domain/customers.CustomerRepository.Create":                                                                "FindByWooCustomerID, then parties.Finder (VAT, KVK, IBAN, email)",
	"application/channels/import_woo_orders_create.go: application/channels.ImportWooOrdersUseCase.createOne -> domain/oms.SalesOrderRepository.Create":                                                                   "findImportedOrder (sales_order_origins), unique index as backstop",
	"application/channels/import_woo_orders_customer.go: application/channels.ImportWooOrdersUseCase.resolveOrCreateCustomer -> domain/customers.CustomerRepository.Create":                                               "FindByWooCustomerID / FindByEmail, then parties.Finder",
	"application/channels/import_woo_products.go: application/channels.ImportWooProductsUseCase.importOne -> domain/pms.ProductRepository.Create":                                                                         "listing FindByExternalID, then pms SKUFinder (SKU code, GTIN); without either a name pair is only proposed",
	"application/channels/import_woo_products.go: application/channels.ImportWooProductsUseCase.importOne -> domain/pms.SKURepository.Create":                                                                             "as the product: listing, then pms SKUFinder",
	"application/channels/import_woo_products.go: application/channels.ImportWooProductsUseCase.importOne -> domain/pms.VariantRepository.Create":                                                                         "as the product: listing, then pms SKUFinder",
	"application/emailin/poll.go: application/emailin.Poller.add -> application/emailin.DocumentAdder.AddFromEmail":                                                                                                       "incoming.Service.AddFromEmail, checked below",
	"application/incoming/email.go: application/incoming.Service.AddFromEmail -> domain/incoming.Repository.Create":                                                                                                       "the mail once (CreateEmail key), each file through the incoming Finder (sha256: linkMailed)",
	"application/incoming/reading.go: application/incoming.Service.SupplierFromReading -> application/incoming.SupplierCreator.Execute":                                                                                   "parties.Finder; links only on a single strong match",
	"application/mbimport/existing_transactions.go: application/mbimport.run.adoptOrRecord -> application/mbimport.Targets.RecordTransaction":                                                                             "ExistingTransactions (banking.TransactionFinder) per batch; adopted rows are not recorded",
	"application/mbimport/run.go: application/mbimport.create -> application/mbimport.Targets.CreateCustomer":                                                                                                             "import link, then Party.Match on the known parties (VAT, KVK, email; a name only goes to review)",
	"application/mbimport/run.go: application/mbimport.create -> application/mbimport.Targets.CreateSupplier":                                                                                                             "import link, then Party.Match on the known parties (VAT, KVK, email; a name only goes to review)",
	"application/mbimport/run.go: application/mbimport.run.asset -> application/mbimport.Targets.CreateAsset":                                                                                                             "the asset once (import link); its accounts through SetUpAccounts, which takes the existing ones by role/RGS",
	"application/mbimport/run.go: application/mbimport.run.ensureChart -> application/mbimport.Targets.SetUpChart":                                                                                                        "only when the shop has no chart set up (setups.Get)",
	"application/mbimport/run.go: application/mbimport.run.externalSale -> application/mbimport.Targets.RecordSalesInvoice":                                                                                               "import link, orderOf (the order's invoice), existingSales (invoices FindExisting)",
	"application/mbimport/run.go: application/mbimport.run.ledgerAccount -> application/mbimport.Targets.AddAccount":                                                                                                      "import link, then mbimport.MatchAccount (number, RGS code, name within the type)",
	"application/mbimport/run.go: application/mbimport.run.matchMutation -> application/mbimport.Targets.MatchPart":                                                                                                       "TransactionMatched first; banking.Service.Link books a waiting payment",
	"application/mbimport/run.go: application/mbimport.run.matchPayment -> application/mbimport.Targets.MatchPart":                                                                                                        "MatchRecorded first (the payment recorded with the document); Link books a waiting payment",
	"application/mbimport/run.go: application/mbimport.run.purchase -> application/mbimport.Targets.RecordPurchase":                                                                                                       "import link, then ExistingPurchase (incoming FindExisting: file, supplier + number + total)",
	"application/mbimport/run.go: application/mbimport.run.purchasePayments -> application/mbimport.Targets.RecordPurchasePayment":                                                                                        "paydedupe (source id, else same amount within days); none when the document has payments",
	"application/mbimport/run.go: application/mbimport.run.salePayments -> application/mbimport.Targets.RecordInvoicePayment":                                                                                             "paydedupe (source id, else same amount within days); none when the invoice has payments",
	"application/mbimport/run.go: application/mbimport.run.salesInvoice -> application/mbimport.Targets.RecordSalesInvoice":                                                                                               "import link, orderOf / numberedAsOrder (the order's invoice), existingSales (invoices FindExisting)",
	"application/oms/receive_pos_sales_order.go: application/oms.ReceivePOSSalesOrderUseCase.Execute -> domain/oms.SalesOrderPaymentRepository.CreateForSalesOrder":                                                       "the order's own payment, after findReceived",
	"application/oms/receive_pos_sales_order.go: application/oms.ReceivePOSSalesOrderUseCase.Execute -> domain/oms.SalesOrderRepository.Create":                                                                           "findReceived (sales_order_origins: POS + external order id)",
	"application/orderrules/apply.go: application/orderrules.Applier.Apply -> application/orderrules.invoicer.FromOrderUnder":                                                                                             "invoiceOfOrder: the order's invoice, one naming it, or one numbered as it with its total (invoices Finder)",
	"application/orderrules/apply.go: application/orderrules.Applier.Apply -> application/orderrules.invoicer.Issue":                                                                                                      "records no payment: shares issueDraft with IssueSettled, which goes through paydedupe",
	"application/orderrules/apply.go: application/orderrules.Applier.Apply -> application/orderrules.invoicer.IssueSettled":                                                                                               "paydedupe with the order as source (invoices IssueSettled)",
	"application/procurement/create_product_and_link_line_item.go: application/procurement.CreateProductAndLinkLineItemUseCase.Execute -> application/procurement.createProductForLinkingUC.Execute":                      "FindSKUUseCase (pms SKUFinder: SKU code, GTIN) first",
	"application/procurement/create_product_and_link_line_item.go: application/procurement.CreateProductAndLinkLineItemUseCase.Execute -> application/procurement.createSKUForLinkingUC.Execute":                          "FindSKUUseCase first",
	"application/procurement/create_product_and_link_line_item.go: application/procurement.CreateProductAndLinkLineItemUseCase.Execute -> application/procurement.createVariantForLinkingUC.Execute":                      "FindSKUUseCase first",
	"application/procurement/create_supplier_and_assign_to_purchase_order.go: application/procurement.CreateSupplierAndAssignToPurchaseOrderUseCase.Execute -> application/procurement.createSupplierForAssignUC.Execute": "FindByName: a typed name is all it has (no VAT/KVK/IBAN for parties.Finder)",
	"application/procurement/upload_invoice.go: application/procurement.UploadInvoiceUseCase.linkIncoming -> domain/incoming.Repository.Create":                                                                           "storedDraft (incoming Finder, sha256 + supplier): a draft or a document received before is taken",
	"application/channels/run_manual_woo_import.go: application/channels.RunManualWooImportUseCase.Execute -> application/channels.customersImportExecutor.Execute":                                                       "runs the Woo customer import, checked above",
	"application/channels/run_manual_woo_import.go: application/channels.RunManualWooImportUseCase.Execute -> application/channels.ordersImportExecutor.Execute":                                                          "runs the Woo order import, checked above",
	"application/channels/run_manual_woo_import.go: application/channels.RunManualWooImportUseCase.Execute -> application/channels.productsImportExecutor.Execute":                                                        "runs the Woo product import, checked above",
	"infrastructure/mbimporttargets/targets.go: infrastructure/mbimporttargets.Targets.AddAccount -> infrastructure/repositories.LedgerRepo.CreateAll":                                                                    "reached from run.ledgerAccount after MatchAccount",
	"infrastructure/mbimporttargets/targets.go: infrastructure/mbimporttargets.Targets.CreateCustomer -> application/customers.CreateCustomerUseCase.Execute":                                                             "reached from mbimport create after Party.Match",
	"infrastructure/mbimporttargets/targets.go: infrastructure/mbimporttargets.Targets.CreateSupplier -> application/suppliers.CreateSupplierUseCase.Execute":                                                             "reached from mbimport create after Party.Match",
	"infrastructure/mbimporttargets/targets.go: infrastructure/mbimporttargets.Targets.MatchPart -> application/banking.Service.Link":                                                                                     "banking Link books a waiting payment (waitingFor)",
	"infrastructure/mbimporttargets/targets.go: infrastructure/mbimporttargets.Targets.RecordInvoicePayment -> application/invoices.Service.RecordPayment":                                                                "RecordPayment with the import as Source: paydedupe",
	"infrastructure/mbimporttargets/targets.go: infrastructure/mbimporttargets.Targets.RecordPurchase -> application/incoming.Service.Create":                                                                             "reached from run.purchase after ExistingPurchase",
	"infrastructure/mbimporttargets/targets.go: infrastructure/mbimporttargets.Targets.RecordPurchasePayment -> application/incoming.Service.RecordPayment":                                                               "RecordPayment with the import as Source: paydedupe",
	"infrastructure/mbimporttargets/targets.go: infrastructure/mbimporttargets.Targets.RecordSalesInvoice -> application/invoices.Service.RecordExternal":                                                                 "reached from run.salesInvoice/externalSale after the order and FindExisting checks; ErrExternalNumberTaken as backstop",
	"infrastructure/mbimporttargets/targets.go: infrastructure/mbimporttargets.Targets.RecordTransaction -> application/banking.Service.CreateTransaction":                                                                "reached from adoptOrRecord after ExistingTransactions",
	"infrastructure/mbimporttargets/targets.go: infrastructure/mbimporttargets.Targets.SetUpChart -> infrastructure/repositories.LedgerRepo.CreateAll":                                                                    "only when no chart is set up",
	"infrastructure/mbimporttargets/targets.go: infrastructure/mbimporttargets.Targets.setUpAssetAccounts -> application/assets.Service.SetUpAccounts":                                                                    "SetUpAccounts takes the accounts the roles have, by role or RGS code, before adding",
}
