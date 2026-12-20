import { useId, useMemo, useState } from 'react'
import clsx from 'clsx'
import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { BookOpen, CreditCard, Blocks, Building2, FileText, Palette, Receipt, Package, Truck, Globe, Zap, Shield, Bell, Plug, TrendingUp, PackageCheck, Workflow, Mail, Landmark, Download, Search, SearchCheck, Calculator, BadgeCheck, ListChecks, TextCursorInput, ArrowLeftRight, Smartphone } from 'lucide-react'
import { groupSections, matchSections, SECTION_IDS, type SectionId, type SectionText } from './sections'

type SettingsT = TFunction<['settings', 'common']>

const ICONS: Record<SectionId, React.ElementType> = {
  setup: ListChecks, company: Building2, senders: BadgeCheck, modules: Blocks, appearance: Palette, integrations: Plug, inventory: Package, fulfillment: PackageCheck,
  shipping: Truck, localization: Globe, 'vat-codes': Receipt, layouts: FileText, workflows: Workflow, 'payment-methods': CreditCard, chart: BookOpen, bookkeeping: Calculator,
  'email-in': Mail, 'bank-connections': Landmark, 'exchange-rates': ArrowLeftRight, lookups: SearchCheck, 'custom-fields': TextCursorInput, 'moneybird-import': Download, pricing: TrendingUp, automation: Zap,
  security: Shield, notifications: Bell, 'mobile-app': Smartphone,
}

// Each section's text, in the UI language.
function sectionText(t: SettingsT, id: SectionId): SectionText {
  switch (id) {
    case 'setup': return { id, label: t('sections.setup'), description: t('sections.setupText'), keywords: t('sections.setupKeywords') }
    case 'company': return { id, label: t('sections.company'), description: t('sections.companyText'), keywords: t('sections.companyKeywords') }
    case 'senders': return { id, label: t('sections.senders'), description: t('sections.sendersText'), keywords: t('sections.sendersKeywords') }
    case 'modules': return { id, label: t('sections.modules'), description: t('sections.modulesText'), keywords: t('sections.modulesKeywords') }
    case 'appearance': return { id, label: t('sections.appearance'), description: t('sections.appearanceText'), keywords: t('sections.appearanceKeywords') }
    case 'integrations': return { id, label: t('sections.integrations'), description: t('sections.integrationsText'), keywords: t('sections.integrationsKeywords') }
    case 'inventory': return { id, label: t('sections.inventory'), description: t('sections.inventoryText'), keywords: t('sections.inventoryKeywords') }
    case 'fulfillment': return { id, label: t('sections.fulfillment'), description: t('sections.fulfillmentText'), keywords: t('sections.fulfillmentKeywords') }
    case 'shipping': return { id, label: t('sections.shipping'), description: t('sections.shippingText'), keywords: t('sections.shippingKeywords') }
    case 'localization': return { id, label: t('sections.localization'), description: t('sections.localizationText'), keywords: t('sections.localizationKeywords') }
    case 'vat-codes': return { id, label: t('sections.vatCodes'), description: t('sections.vatCodesText'), keywords: t('sections.vatCodesKeywords') }
    case 'layouts': return { id, label: t('sections.layouts'), description: t('sections.layoutsText'), keywords: t('sections.layoutsKeywords') }
    case 'payment-methods': return { id, label: t('sections.paymentMethods'), description: t('sections.paymentMethodsText'), keywords: t('sections.paymentMethodsKeywords') }
    case 'workflows': return { id, label: t('sections.workflows'), description: t('sections.workflowsText'), keywords: t('sections.workflowsKeywords') }
    case 'chart': return { id, label: t('sections.chart'), description: t('sections.chartText'), keywords: t('sections.chartKeywords') }
    case 'bookkeeping': return { id, label: t('sections.bookkeeping'), description: t('sections.bookkeepingText'), keywords: t('sections.bookkeepingKeywords') }
    case 'email-in': return { id, label: t('sections.emailIn'), description: t('sections.emailInText'), keywords: t('sections.emailInKeywords') }
    case 'bank-connections': return { id, label: t('sections.bankConnections'), description: t('sections.bankConnectionsText'), keywords: t('sections.bankConnectionsKeywords') }
    case 'exchange-rates': return { id, label: t('sections.exchangeRates'), description: t('sections.exchangeRatesText'), keywords: t('sections.exchangeRatesKeywords') }
    case 'lookups': return { id, label: t('sections.lookups'), description: t('sections.lookupsText'), keywords: t('sections.lookupsKeywords') }
    case 'custom-fields': return { id, label: t('sections.customFields'), description: t('sections.customFieldsText'), keywords: t('sections.customFieldsKeywords') }
    case 'moneybird-import': return { id, label: t('sections.moneybirdImport'), description: t('sections.moneybirdImportText'), keywords: t('sections.moneybirdImportKeywords') }
    case 'pricing': return { id, label: t('sections.pricing'), description: t('sections.pricingText'), keywords: t('sections.pricingKeywords') }
    case 'automation': return { id, label: t('sections.automation'), description: t('sections.automationText'), keywords: t('sections.automationKeywords') }
    case 'security': return { id, label: t('sections.security'), description: t('sections.securityText'), keywords: t('sections.securityKeywords') }
    case 'notifications': return { id, label: t('sections.notifications'), description: t('sections.notificationsText'), keywords: t('sections.notificationsKeywords') }
    case 'mobile-app': return { id, label: t('sections.mobileApp'), description: t('sections.mobileAppText'), keywords: t('sections.mobileAppKeywords') }
  }
}

interface Props {
  active: SectionId
  shown: (id: SectionId) => boolean
  onSelect: (id: SectionId) => void
}

// SettingsNav is the Settings sidebar: the sections under their groups,
// and a search box that narrows them by label, description or what a
// section holds. Up/Down move through the results, Enter opens one,
// Escape clears the search.
export function SettingsNav({ active, shown, onSelect }: Props) {
  const { t } = useTranslation(['settings', 'common'])
  const [query, setQuery] = useState('')
  const [cursor, setCursor] = useState(0)
  const listId = useId()

  const texts = useMemo(() => {
    const m = new Map<SectionId, SectionText>()
    for (const id of SECTION_IDS) if (shown(id)) m.set(id, sectionText(t, id))
    return m
  }, [t, shown])
  const matches = useMemo(() => matchSections(query, [...texts.values()]), [query, texts])
  const searching = query.trim() !== ''
  const highlighted = Math.min(cursor, Math.max(matches.length - 1, 0))

  const open = (id: SectionId) => {
    setQuery('')
    setCursor(0)
    onSelect(id)
  }

  const onKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Escape') {
      setQuery('')
      setCursor(0)
      return
    }
    if (!searching || matches.length === 0) return
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      setCursor(Math.min(highlighted + 1, matches.length - 1))
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      setCursor(Math.max(highlighted - 1, 0))
    } else if (e.key === 'Enter') {
      e.preventDefault()
      open(matches[highlighted].id as SectionId)
    }
  }

  return (
    <div className="w-56 border-r border-line bg-sunken flex flex-col overflow-hidden">
      <div className="px-4 py-3 border-b border-line space-y-2">
        <p className="text-xs font-semibold text-ink">{t('title')}</p>
        <div className="relative">
          <Search size={12} className="absolute left-2 top-1/2 -translate-y-1/2 text-ink-4 pointer-events-none" aria-hidden />
          <input
            type="search"
            value={query}
            onChange={e => { setQuery(e.target.value); setCursor(0) }}
            onKeyDown={onKeyDown}
            aria-label={t('search.label')}
            placeholder={t('search.placeholder')}
            aria-controls={searching ? listId : undefined}
            aria-activedescendant={searching && matches.length > 0 ? `${listId}-${highlighted}` : undefined}
            className="w-full pl-6 pr-2 py-1.5 text-xs rounded-lg bg-raised border border-line text-ink placeholder:text-ink-4 outline-none focus:ring-1 focus:ring-focus"
          />
        </div>
      </div>
      <nav aria-label={t('title')} className="flex-1 py-2 px-2 overflow-y-auto">
        {searching ? (
          matches.length === 0 ? (
            <p className="px-2.5 py-2 text-xs text-ink-4">{t('search.none', { query: query.trim() })}</p>
          ) : (
            <ul id={listId} role="listbox" aria-label={t('search.label')}>
              {matches.map((m, i) => {
                const id = m.id as SectionId
                const text = texts.get(id)!
                const Icon = ICONS[id]
                const on = i === highlighted
                return (
                  <li
                    key={id}
                    id={`${listId}-${i}`}
                    role="option"
                    aria-selected={on}
                    data-section={id}
                    onMouseDown={e => e.preventDefault()}
                    onClick={() => open(id)}
                    onMouseEnter={() => setCursor(i)}
                    className={clsx('flex items-start gap-2.5 px-2.5 py-2 rounded-lg mb-0.5 cursor-pointer', on ? 'bg-accent/10 text-accent' : 'text-ink-3')}
                  >
                    <Icon size={14} className={clsx('mt-px shrink-0', on && 'text-accent')} />
                    <span className="min-w-0">
                      <span className="block text-xs font-medium">{text.label}</span>
                      {m.hint && <span className="block text-2xs text-ink-4 truncate">{m.hint}</span>}
                    </span>
                  </li>
                )
              })}
            </ul>
          )
        ) : (
          groupSections(shown).map(g => (
            <div key={g.id} role="group" aria-label={t(`groups.${g.id}`)} className="mb-3 last:mb-0">
              <p className="px-2.5 pt-1 pb-1 text-2xs font-semibold uppercase tracking-wide text-ink-4" aria-hidden>{t(`groups.${g.id}`)}</p>
              {g.sections.map(id => {
                const Icon = ICONS[id]
                const on = active === id
                return (
                  <button
                    key={id}
                    onClick={() => onSelect(id)}
                    aria-current={on ? 'page' : undefined}
                    className={clsx(
                      'w-full flex items-center gap-2.5 px-2.5 py-2 rounded-lg text-left mb-0.5 transition-colors',
                      on ? 'bg-accent/10 text-accent' : 'text-ink-3 hover:bg-raised',
                    )}
                  >
                    <Icon size={14} className={on ? 'text-accent' : ''} />
                    <span className="text-xs font-medium flex-1">{texts.get(id)?.label}</span>
                  </button>
                )
              })}
            </div>
          ))
        )}
      </nav>
    </div>
  )
}
