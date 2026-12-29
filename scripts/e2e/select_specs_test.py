#!/usr/bin/env python3
"""Tests for select_specs.py and the module map it reads."""
import pathlib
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
        mods = {mod for g in self.m["groups"].values() for mod in g["modules"]} | set(self.m["full_modules"])
        self.assertEqual(sorted(v for v in self.m["aliases"].values() if v not in mods), [])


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
        for p in ["backend/internal/tenant/tenant.go", "backend/cmd/relay/main.go", "frontend/e2e/fixtures.ts",
                  "frontend/src/components/common/Dialog.tsx", "backend/domain/events/record.go",
                  "frontend/src/i18n/locales/en/common.json", "frontend/src/App.tsx"]:
            self.assertIsNone(self.sel(p)["specs"], p)

    def test_fixture_modules_run_everything(self):
        for p in ["backend/application/oms/edit_sales_order.go", "frontend/src/settings/Page.tsx"]:
            self.assertIsNone(self.sel(p)["specs"], p)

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
        self.assertIsNone(self.sel("backend/domain/events/actions_oms.go")["specs"])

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
