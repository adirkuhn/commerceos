import { describe, expect, it } from 'vitest'
import { fromForm, toForm } from '../taxFigures'
import { params2025 } from './taxFixtures'


describe('tax figures form', () => {
  it('shows euros and percent, and reads them back', () => {
    const f = toForm(params2025)
    expect(f.selfEmployed).toBe('2470.00')
    expect(f.smeExemption).toBe('12.70')
    expect(f.kiaPhaseOut).toBe('7.56')
    const { year: _y, source: _s, ...input } = params2025
    expect(fromForm(f)).toEqual(input)
  })

  it('takes a comma, and leaves blank lines out of the sources', () => {
    const f = { ...toForm(params2025), selfEmployed: '1200,50', sources: '\n https://a \n\nhttps://b' }
    expect(fromForm(f)?.self_employed_minor).toBe(120050)
    expect(fromForm(f)?.sources).toEqual(['https://a', 'https://b'])
  })

  it('is null while a field is not a figure', () => {
    expect(fromForm({ ...toForm(params2025), smeExemption: '101' })).toBeNull()
    expect(fromForm({ ...toForm(params2025), kiaFixed: '-1' })).toBeNull()
    expect(fromForm({ ...toForm(params2025), hours: '12.5' })).toBeNull()
    expect(fromForm({ ...toForm(params2025), starter: '' })).toBeNull()
  })
})
