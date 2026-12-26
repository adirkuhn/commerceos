
import { useTranslation } from 'react-i18next'
import { useLocation, useNavigate } from 'react-router-dom'
import { subPathSegments } from '../routes'
import { useStackNavigation } from '../routing/useStackNavigation'
import { ConnectionRoute } from '../integrations/ConnectionRoute'
import WooCommerceSyncSettingsPage from '../integrations/WooCommerceSyncSettingsPage'
import { PickingModeSection } from '../settings/PickingModeSection'
import { CompanyProfileSection } from '../settings/company/CompanyProfileSection'
import { NotificationPreferencesSection } from '../settings/notifications/NotificationPreferencesSection'
import { AutomationSection, SecuritySection } from '../settings/ManagedElsewhereSections'
import { lm2Origin } from '../auth/loginConfig'
import { SETTINGS_PATH } from '../settings/settingsPaths'
import { IntegrationsSettingsSection } from '../settings/IntegrationsSettingsSection'
import { InventorySyncRulesSection } from '../settings/InventorySyncRulesSection'
import { ExpiryAlertSection } from '../settings/ExpiryAlertSection'
import { LowStockThresholdSection } from '../settings/LowStockThresholdSection'
import { PricingMarginSection } from '../settings/PricingMarginSection'
import { LocalizationSettingsSection } from '../settings/LocalizationSettingsSection'
import { AppearanceSection } from '../settings/appearance/AppearanceSection'
import { ModulesSection } from '../settings/ModulesSection'
import { ShippingSettingsSection } from '../settings/ShippingSettingsSection'
import { VatCodesSection } from '../bookkeeping/VatCodesSection'
import { ChartSection } from '../bookkeeping/ChartSection'
import { BookkeepingSettingsSection } from '../bookkeeping/settings/BookkeepingSettingsSection'
import { OrdersOffTotalPage } from '../bookkeeping/settings/OrdersOffTotalPage'
import { DocumentLayoutsSection } from '../layouts/DocumentLayoutsSection'
import { SenderIdentitiesSection } from '../senders/SenderIdentitiesSection'
import { PaymentMethodsSection } from '../paymentmethods/PaymentMethodsSection'
import { AutoRefundSection } from '../settings/AutoRefundSection'
import { WooRefundMethodsSection } from '../settings/WooRefundMethodsSection'
import { CustomFieldsSection } from '../customfields/CustomFieldsSection'
import { WorkflowsSection } from '../workflows/WorkflowsSection'
import { EmailInSection } from '../incoming/EmailInSection'
import { BankConnectionSettingsSection } from '../bank/BankConnectionSettingsSection'
import { LookupSettingsSection } from '../lookups/LookupSettingsSection'
import { ExchangeRatesSection } from '../fx/ExchangeRatesSection'
import { SetupChecklistSection } from '../setup/SetupChecklistSection'
import { MoneybirdImportSection } from '../mbimport/MoneybirdImportSection'
import { useModules } from '../modules/ModulesProvider'
import { SettingsNav } from '../settings/SettingsNav'
import { MobileAppSection } from '../devices/MobileAppSection'
import { isSectionId, SECTION_MODULE, type SectionId } from '../settings/sections'

const DEFAULT_SECTION: SectionId = 'company'
const INTEGRATIONS_SECTION_PATH = `${SETTINGS_PATH}/integrations`

function sectionPath(id: SectionId): string {
  return id === DEFAULT_SECTION ? SETTINGS_PATH : `${SETTINGS_PATH}/${id}`
}

// Each section is a URL (/settings/tax, ...), as is a connection's sync
// settings page (/settings/integrations/<connectionId>) and the tax class
// editor (/settings/tax/classes/<id|new>) -- refresh and Back keep the
// user where they were. An unknown section shows Company.
export default function Settings() {
  const location = useLocation()
  const navigate = useNavigate()
  const { t } = useTranslation(['settings', 'common'])
  const { open, exitTo } = useStackNavigation()
  const { isOn } = useModules()
  const shown = (id: SectionId) => { const m = SECTION_MODULE[id]; return !m || isOn(m) }
  const [sectionSegment, connectionId] = subPathSegments(location.pathname, SETTINGS_PATH)
  const activeSection: SectionId = isSectionId(sectionSegment) && shown(sectionSegment) ? sectionSegment : DEFAULT_SECTION
  const setActiveSection = (id: SectionId) => {
    if (id !== activeSection) navigate(sectionPath(id))
  }

  if (activeSection === 'integrations' && connectionId) {
    const back = () => exitTo(INTEGRATIONS_SECTION_PATH)
    return (
      <ConnectionRoute connectionId={connectionId} onBack={back}>
        {connection => <WooCommerceSyncSettingsPage connection={connection} onClose={back} />}
      </ConnectionRoute>
    )
  }

  return (
    <div className="flex h-full overflow-hidden">
      <SettingsNav active={activeSection} shown={shown} onSelect={setActiveSection} />

      {/* Content */}
      <div className="flex-1 overflow-auto p-6">
        {activeSection === 'setup' && <SetupChecklistSection />}

        {activeSection === 'company' && <CompanyProfileSection />}

        {activeSection === 'senders' && <SenderIdentitiesSection />}

        {activeSection === 'modules' && <ModulesSection />}

        {activeSection === 'vat-codes' && <VatCodesSection />}

        {activeSection === 'layouts' && <DocumentLayoutsSection />}

        {activeSection === 'workflows' && <WorkflowsSection workflowId={connectionId} />}

        {activeSection === 'payment-methods' && <><PaymentMethodsSection /><AutoRefundSection /><WooRefundMethodsSection /></>}

        {activeSection === 'chart' && <ChartSection />}

        {activeSection === 'bookkeeping' && (connectionId === 'orders-off-total' ? <OrdersOffTotalPage /> : <BookkeepingSettingsSection />)}

        {activeSection === 'email-in' && <EmailInSection />}

        {activeSection === 'bank-connections' && <BankConnectionSettingsSection />}
        {activeSection === 'exchange-rates' && <ExchangeRatesSection />}
        {activeSection === 'lookups' && <LookupSettingsSection />}
        {activeSection === 'custom-fields' && <CustomFieldsSection />}
        {activeSection === 'moneybird-import' && <MoneybirdImportSection />}

        {activeSection === 'appearance' && <AppearanceSection />}

        {activeSection === 'shipping' && <ShippingSettingsSection />}

        {activeSection === 'integrations' && <IntegrationsSettingsSection onConfigure={c => open(`${INTEGRATIONS_SECTION_PATH}/${encodeURIComponent(c.id)}`)} />}

        {activeSection === 'inventory' && (
          <div className="max-w-2xl space-y-6">
            <div>
              <h2 className="text-base font-semibold text-ink mb-1">{t('sections.inventory')}</h2>
              <p className="text-xs text-ink-4">{t('inventory.subtitle')}</p>
            </div>

            <InventorySyncRulesSection />
            <ExpiryAlertSection />
            <LowStockThresholdSection />
          </div>
        )}

        {activeSection === 'fulfillment' && <PickingModeSection />}
        {activeSection === 'localization' && <LocalizationSettingsSection />}

        {activeSection === 'pricing' && (
          <div className="max-w-2xl space-y-6">
            <div>
              <h2 className="text-base font-semibold text-ink mb-1">{t('sections.pricing')}</h2>
              <p className="text-xs text-ink-4">{t('pricing.subtitle')}</p>
            </div>
            <PricingMarginSection />
          </div>
        )}

        {activeSection === 'automation' && <AutomationSection />}

        {activeSection === 'security' && <SecuritySection lm2Url={lm2Origin()} />}

        {activeSection === 'notifications' && <NotificationPreferencesSection />}

        {activeSection === 'mobile-app' && <MobileAppSection />}

      </div>
    </div>
  )
}
