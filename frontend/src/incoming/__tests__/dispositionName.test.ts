import { describe, it, expect } from 'vitest'
import { dispositionName } from '../api'

describe('dispositionName', () => {
  it('reads the name a file downloads as', () => {
    expect(dispositionName('inline; filename="Paper Shop F-17.pdf"')).toBe('Paper Shop F-17.pdf')
    expect(dispositionName('attachment; filename=ubl.xml')).toBe('ubl.xml')
    expect(dispositionName("inline; filename*=utf-8''Caf%C3%A9%20Noord%20F-1.pdf")).toBe('Café Noord F-1.pdf')
    expect(dispositionName('inline')).toBeNull()
    expect(dispositionName(null)).toBeNull()
  })
})
