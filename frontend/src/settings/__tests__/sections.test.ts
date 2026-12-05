import { describe, it, expect } from 'vitest'
import { SETTINGS_GROUPS, SECTION_IDS, groupSections, matchSections, type SectionText } from '../sections'

const text = (id: string, label: string, description = '', keywords = ''): SectionText => ({ id, label, description, keywords })

describe('settings groups', () => {
  it('puts every section in exactly one group', () => {
    const grouped = SETTINGS_GROUPS.flatMap(g => g.sections)
    expect([...grouped].sort()).toEqual([...SECTION_IDS].sort())
    expect(new Set(grouped).size).toBe(grouped.length)
  })

  it('has the seven agreed groups in order', () => {
    expect(SETTINGS_GROUPS.map(g => g.id)).toEqual(['company', 'sales', 'financial', 'warehouse', 'channels', 'data', 'account'])
  })

  it('keeps the Moneybird import under Data & import', () => {
    expect(SETTINGS_GROUPS.find(g => g.id === 'data')?.sections).toContain('moneybird-import')
  })

  it('groupSections drops hidden sections and the groups left empty', () => {
    const shown = (id: string) => id !== 'moneybird-import' && id !== 'custom-fields'
    const groups = groupSections(shown)
    expect(groups.find(g => g.id === 'data')).toBeUndefined()
    expect(groups.flatMap(g => g.sections)).not.toContain('moneybird-import')
    expect(groups.find(g => g.id === 'company')?.sections[0]).toBe('company')
  })
})

describe('matchSections', () => {
  const all = [
    text('company', 'Company', 'Business name, address, tax IDs', 'legal name, IBAN, KVK'),
    text('localization', 'Localization', 'Currency, timezone, language', 'time zone, date format'),
    text('vat-codes', 'VAT', 'Your country, VAT codes and return boxes', 'OSS, tax codes'),
    text('moneybird-import', 'Import from Moneybird', 'Bring an administration in, once', 'migrate, token'),
  ]

  it('an empty query matches nothing (the grouped list shows instead)', () => {
    expect(matchSections('  ', all)).toEqual([])
  })

  it('matches on the label, case-insensitive', () => {
    expect(matchSections('vat', all).map(m => m.id)).toEqual(['vat-codes'])
  })

  it('matches on a keyword and says which one', () => {
    expect(matchSections('iban', all)).toEqual([{ id: 'company', hint: 'IBAN' }])
  })

  it('matches on the description', () => {
    expect(matchSections('timezone', all)).toEqual([{ id: 'localization', hint: 'Currency, timezone, language' }])
  })

  it('needs every word, in any field', () => {
    expect(matchSections('moneybird token', all).map(m => m.id)).toEqual(['moneybird-import'])
    expect(matchSections('moneybird iban', all)).toEqual([])
  })

  it('ignores accents both ways', () => {
    const pt = [text('localization', 'Localização', 'Moeda, fuso horário, idioma')]
    expect(matchSections('localizacao', pt).map(m => m.id)).toEqual(['localization'])
    expect(matchSections('HORÁRIO', pt).map(m => m.id)).toEqual(['localization'])
  })

  it('lists label matches before keyword-only matches', () => {
    const two = [text('a', 'Shipping', '', ''), text('b', 'Company', '', 'shipping address')]
    expect(matchSections('ship', [two[1], two[0]]).map(m => m.id)).toEqual(['a', 'b'])
  })

  it('gives no hint when the label itself matched', () => {
    expect(matchSections('company', all)).toEqual([{ id: 'company', hint: '' }])
  })
})
