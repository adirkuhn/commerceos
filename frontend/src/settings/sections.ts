import type { ModuleId } from '../modules/modules'

// Every Settings section, by its URL segment (/settings/<id>).
export const SECTION_IDS = [
  'company', 'senders', 'modules', 'appearance', 'integrations', 'inventory', 'fulfillment', 'shipping', 'localization',
  'vat-codes', 'layouts', 'workflows', 'payment-methods', 'chart', 'bookkeeping', 'email-in', 'bank-connections', 'exchange-rates', 'lookups', 'custom-fields', 'moneybird-import',
  'pricing', 'automation', 'security', 'notifications', 'mobile-app', 'setup',
] as const

export type SectionId = typeof SECTION_IDS[number]

export type GroupId = 'company' | 'sales' | 'financial' | 'warehouse' | 'channels' | 'data' | 'account'

export interface SettingsGroup {
  id: GroupId
  sections: SectionId[]
}

// How the sections are grouped in the Settings sidebar, in order. Grouping
// is only visual: each section keeps its own /settings/<id> URL.
export const SETTINGS_GROUPS: SettingsGroup[] = [
  { id: 'company', sections: ['company', 'senders', 'localization', 'appearance', 'modules', 'setup'] },
  { id: 'sales', sections: ['layouts', 'workflows', 'pricing'] },
  { id: 'financial', sections: ['vat-codes', 'payment-methods', 'chart', 'bookkeeping', 'exchange-rates', 'bank-connections', 'email-in'] },
  { id: 'warehouse', sections: ['inventory', 'fulfillment', 'shipping'] },
  { id: 'channels', sections: ['integrations', 'lookups', 'automation'] },
  { id: 'data', sections: ['custom-fields', 'moneybird-import'] },
  { id: 'account', sections: ['notifications', 'security', 'mobile-app'] },
]

// Sections that belong to a module show only while it is on.
export const SECTION_MODULE: Partial<Record<SectionId, ModuleId>> = {
  chart: 'financial', bookkeeping: 'financial', 'email-in': 'financial', 'bank-connections': 'financial', 'moneybird-import': 'financial', workflows: 'invoices',
}

export function isSectionId(s: string): s is SectionId {
  return (SECTION_IDS as readonly string[]).includes(s)
}

// groupSections is SETTINGS_GROUPS with only the sections shown, leaving
// out a group that has none.
export function groupSections(shown: (id: SectionId) => boolean): SettingsGroup[] {
  return SETTINGS_GROUPS
    .map(g => ({ id: g.id, sections: g.sections.filter(shown) }))
    .filter(g => g.sections.length > 0)
}

// A section's searchable text, in the UI language. keywords is a
// comma-separated list of what the section holds (its field labels).
export interface SectionText {
  id: string
  label: string
  description: string
  keywords: string
}

export interface SectionMatch {
  id: string
  // What matched, when it was not the label: a keyword or the description.
  hint: string
}

function fold(s: string): string {
  return s.normalize('NFD').replace(/[̀-ͯ]/g, '').toLowerCase()
}

// matchSections finds the sections whose label, description or keywords
// hold every word of query (case and accents ignored). Sections whose
// label holds them all come first.
export function matchSections(query: string, sections: SectionText[]): SectionMatch[] {
  const words = fold(query).split(/\s+/).filter(Boolean)
  if (words.length === 0) return []
  const byLabel: SectionMatch[] = []
  const other: SectionMatch[] = []
  for (const s of sections) {
    const label = fold(s.label)
    const keywords = s.keywords.split(',').map(k => k.trim()).filter(Boolean)
    const all = [label, fold(s.description), ...keywords.map(fold)].join(' \u0000 ')
    if (!words.every(w => all.includes(w))) continue
    const rest = words.filter(w => !label.includes(w))
    if (rest.length === 0) {
      byLabel.push({ id: s.id, hint: '' })
      continue
    }
    const keyword = keywords.find(k => rest.some(w => fold(k).includes(w)))
    other.push({ id: s.id, hint: keyword ?? s.description })
  }
  return [...byLabel, ...other]
}
