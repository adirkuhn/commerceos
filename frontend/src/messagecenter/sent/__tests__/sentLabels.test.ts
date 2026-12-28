import { describe, it, expect } from 'vitest'
import type { TFunction } from 'i18next'
import { dayEnd, dayStart, readLines, sentReason } from '../sentLabels'

const t = ((key: string, o?: Record<string, string>) => `t:${key}${o ? ' ' + JSON.stringify(o) : ''}`) as unknown as TFunction<'messages'>

describe('sentReason', () => {
  it('translates skip codes and shows server errors as given', () => {
    expect(sentReason(t, { status: 'skipped', reason: 'no_recipient' })).toBe('t:sent.reason.noRecipient')
    expect(sentReason(t, { status: 'skipped', reason: 'template_disabled' })).toBe('t:sent.reason.templateDisabled')
    expect(sentReason(t, { status: 'skipped', reason: 'chose_whatsapp' })).toBe('t:sent.reason.choseWhatsApp')
    expect(sentReason(t, { status: 'failed', reason: '550 mailbox unavailable' })).toBe('550 mailbox unavailable')
    expect(sentReason(t, { status: 'sent', reason: '' })).toBe('')
    expect(sentReason(t, { status: 'unknown', reason: '' })).toBe('t:sent.reason.unknown')
    expect(sentReason(t, { status: 'scheduled', reason: '' })).toBe('')
  })
})

describe('dayStart / dayEnd', () => {
  it('span one whole local day', () => {
    const from = new Date(dayStart('2026-10-12'))
    const to = new Date(dayEnd('2026-10-12'))
    expect(from.getHours()).toBe(0)
    expect(from.getDate()).toBe(12)
    expect(to.getDate()).toBe(13)
    expect(to.getHours()).toBe(0)
  })
})

describe('readLines', () => {
  const day = (iso: string) => iso.slice(0, 10)

  it('says nothing without a read receipt: just sent, never not read', () => {
    expect(readLines(t, { recipient: 'ana@example.com', reads: [] }, day)).toEqual([])
    expect(readLines(t, { recipient: 'ana@example.com', reads: undefined as never }, day)).toEqual([])
  })

  it('a message to one address: read on its date', () => {
    expect(readLines(t, { recipient: 'ana@example.com', reads: [{ recipient: 'ana@example.com', read_at: '2026-12-20T09:15:00Z' }] }, day))
      .toEqual(['t:sent.read.on {"date":"2026-12-20"}'])
  })

  it('a message to several: who read it, each on their date', () => {
    expect(readLines(t, { recipient: 'ana@example.com, bo@example.com', reads: [{ recipient: 'bo@example.com', read_at: '2026-12-21T08:00:00Z' }] }, day))
      .toEqual(['t:sent.read.byOn {"recipient":"bo@example.com","date":"2026-12-21"}'])
  })
})
