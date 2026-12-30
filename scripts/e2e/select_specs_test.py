#!/usr/bin/env python3
"""Tests for select_specs.py and the module map it reads."""
import pathlib
import subprocess
import sys
import unittest

sys.path.insert(0, str(pathlib.Path(__file__).parent))
import select_specs as s  # noqa: E402

E2E = s.ROOT / "frontend" / "e2e"


class MapTest(unittest.TestCase):
    def setUp(self):
        self.m = s.load()
        self.specs = {p.name[: -len(".e2e.ts")] for p in E2E.glob("*.e2e.ts")}

    def test_every_spec_is_in_a_group(self):
        mapped = {x for g in self.m["groups"].values() for x in g["specs"]}
        self.assertEqual(sorted(self.specs - mapped), [], "add each new spec to a group in frontend/e2e/modules.json")

    def test_every_mapped_spec_exists(self):
        mapped = {x for g in self.m["groups"].values() for x in g["specs"]}
        self.assertEqual(sorted(mapped - self.specs), [])

    def test_aliases_point_at_modules(self):
        mods = {mod for g in self.m["groups"].values() for mod in g["modules"]}
        self.assertEqual(sorted(v for v in self.m["aliases"].values() if v not in mods), [])
        self.assertEqual(sorted(v for v in self.m["paths"].values() if v not in mods), [])

    def test_fixture_modules_have_specs(self):
        mods = {mod for g in self.m["groups"].values() for mod in g["modules"]}
        self.assertEqual(sorted(set(self.m["fixture_modules"]) - mods), [])

    def test_every_file_has_a_place(self):
        """A new package or file the map cannot place would quietly run the
        whole suite on every pull request that touches it: map it (a module,
        an alias, a path) or list it as shared (FULL) where it is added."""
        files = subprocess.run(["git", "ls-files", "backend", "frontend/src", "ocr-rapid"], cwd=s.ROOT,
                               capture_output=True, text=True, check=True).stdout.split()
        unplaced = sorted(p for p in files
                          if any(r.endswith(": no module") or r.endswith("has no specs mapped")
                                 for r in s.select([p], self.m)["reasons"]))
        self.assertEqual(unplaced, [])


class SelectTest(unittest.TestCase):
    def sel(self, *paths):
        return s.select(paths)

    def test_one_module(self):
        r = self.sel("backend/application/whatsapp/handle_inbound_message.go")
        self.assertTrue(r["run"])
        self.assertIn("e2e/dead-letters.e2e.ts", r["specs"])
        self.assertNotIn("e2e/journal.e2e.ts", r["specs"])

    def test_adapter_alias(self):
        self.assertIn("e2e/woocommerce-refund-methods.e2e.ts", self.sel("backend/infrastructure/woocommerce/client.go")["specs"])

    def test_repository_file_by_prefix(self):
        self.assertIn("e2e/supplier-issues.e2e.ts", self.sel("backend/infrastructure/repositories/procurement_po_repo.go")["specs"])

    def test_frontend_module_and_its_texts(self):
        self.assertIn("e2e/quote-bulk.e2e.ts", self.sel("frontend/src/quotes/QuoteList.tsx")["specs"])
        self.assertIn("e2e/quote-bulk.e2e.ts", self.sel("frontend/src/i18n/locales/nl/quotes.json")["specs"])

    def test_a_changed_spec_runs(self):
        self.assertEqual(self.sel("frontend/e2e/journal.e2e.ts")["specs"], ["e2e/journal.e2e.ts"])

    def test_shared_code_runs_everything(self):
        for p in ["backend/internal/tenant/tenant.go", "backend/cmd/e2etenant/main.go", "frontend/e2e/fixtures.ts",
                  "frontend/src/components/common/Dialog.tsx", "backend/domain/events/record.go",
                  "frontend/src/i18n/locales/en/common.json", "frontend/src/App.tsx", "backend/go.mod",
                  "backend/domain/locale/dates.go", "backend/application/eventrecord/record.go",
                  "backend/infrastructure/consumers/ack.go", "backend/infrastructure/consumers/dead_letter.go"]:
            self.assertIsNone(self.sel(p)["specs"], p)

    def test_fixture_modules_run_their_specs_and_the_smoke_specs(self):
        """The shared fixtures go through these modules, so every spec does;
        a change that breaks them fails the module's own specs too."""
        specs = self.sel("backend/application/oms/edit_sales_order.go", "backend/infrastructure/repositories/oms_repo.go")["specs"]
        self.assertIn("e2e/order-journey.e2e.ts", specs)
        self.assertIn("e2e/shell.e2e.ts", specs)
        self.assertNotIn("e2e/journal.e2e.ts", specs)
        self.assertIn("e2e/shell.e2e.ts", self.sel("frontend/src/settings/Page.tsx")["specs"])

    def test_wiring_and_images_run_the_smoke_specs(self):
        r = self.sel("backend/cmd/scheduler/main.go", "backend/cmd/relay/main.go", "backend/cmd/webhook-processor/main.go",
                     "backend/cmd/webhook-forwarder/main.go", "backend/Dockerfile", "frontend/Dockerfile")
        self.assertEqual(r["specs"], ["e2e/order-journey.e2e.ts", "e2e/shell.e2e.ts"])

    def test_ocr_images_are_the_incoming_module(self):
        for p in ["ocr-rapid/server.py", "backend/Dockerfile.ocrd", "backend/cmd/ocrd/main.go"]:
            self.assertIn("e2e/incoming.e2e.ts", self.sel(p)["specs"] or [], p)

    def test_consumer_by_its_first_word(self):
        self.assertIn("e2e/dead-letters.e2e.ts", self.sel("backend/infrastructure/consumers/bol_push_refused_consumer.go")["specs"])
        specs = self.sel("backend/infrastructure/consumers/stock_expiry_consumers.go")["specs"]
        self.assertIn("e2e/close-to-expiry.e2e.ts", specs, "stock expiry is inventory, not the stock books")

    def test_new_packages_of_the_last_batch(self):
        self.assertIn("e2e/courier-payouts.e2e.ts", self.sel("backend/domain/deliverywindow/window.go")["specs"])
        self.assertIn("e2e/dead-letters.e2e.ts", self.sel("backend/infrastructure/repositories/woo_images_repo.go")["specs"])
        self.assertIsNotNone(self.sel("backend/infrastructure/repositories/email_look_repo.go")["specs"])

    def test_unknown_runs_everything(self):
        self.assertIsNone(self.sel("backend/infrastructure/brandnew/x.go")["specs"])
        self.assertIsNone(self.sel("somewhere/else.txt")["specs"])

    def test_nothing_the_stack_runs(self):
        r = self.sel("docs/orders.md", "backend/application/quotes/x_test.go", "frontend/src/quotes/__tests__/a.test.tsx", "mobile/app.ts")
        self.assertFalse(r["run"])

    def test_boot_level_files_run_the_smoke_specs(self):
        r = self.sel("backend/cmd/api/route_access.go", "backend/infrastructure/db/migrations/20270101000000_x.sql",
                     "frontend/src/auth/actionRules.json", "frontend/src/i18n/locales/nl/errors.json")
        self.assertEqual(r["specs"], ["e2e/order-journey.e2e.ts", "e2e/shell.e2e.ts"])

    def test_event_actions_file_is_its_module(self):
        self.assertIn("e2e/dead-letters.e2e.ts", self.sel("backend/domain/events/actions_integrations.go")["specs"])
        self.assertIn("e2e/sales-order-edit.e2e.ts", self.sel("backend/domain/events/actions_oms.go")["specs"])

    def test_page_file_is_its_module(self):
        self.assertIn("e2e/courier-payouts.e2e.ts", self.sel("frontend/src/pages/Couriers.tsx")["specs"])

    def test_test_only_files_need_no_e2e(self):
        r = self.sel("backend/cmd/api/testdata/route_rules.golden", "backend/cmd/eventcatalog/main.go",
                     "backend/infrastructure/handlers/integrations/x_test.go")
        self.assertFalse(r["run"])

    def test_union_of_modules(self):
        specs = self.sel("backend/application/assistant/x.go", "frontend/src/promotions/P.tsx")["specs"]
        self.assertIn("e2e/assistant.e2e.ts", specs)
        self.assertIn("e2e/modules.e2e.ts", specs)


if __name__ == "__main__":
    unittest.main()
