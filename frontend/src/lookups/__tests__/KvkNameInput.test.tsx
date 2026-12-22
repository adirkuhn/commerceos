// @vitest-environment jsdom
import { useState } from 'react'
import { act, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { CodedApiError } from '../../api/codedApiError'
import type { KvkProfile, KvkResult } from '../types'

const availability: { vies: boolean; kvk: boolean; kvk_source: '' | 'api' | 'website'; token: string } = { vies: false, kvk: true, kvk_source: 'website', token: 'tok' }
vi.mock('../useLookupAvailability', () => ({ useLookupAvailability: () => availability }))
vi.mock('../api', () => ({ searchKvk: vi.fn(), getKvkProfile: vi.fn() }))
import * as api from '../api'
import { KvkNameInput, forgetKvkSuggestions } from '../KvkNameInput'

const result = (n: number, name = `Example ${n} B.V.`): KvkResult =>
  ({ kvk_number: String(10000000 + n), establishment_number: String(100000000000 + n), name, street: 'Voorbeeldstraat 1', city: 'Utrecht', main: n === 1 })

const profile: KvkProfile = {
  kvk_number: '10000002', establishment_number: '100000000002', name: 'Example 2 B.V.', trade_names: [], legal_form: 'B.V.',
  address: { street: 'Voorbeeldstraat', house_number: '1a', postal_code: '1234 AB', city: 'Utrecht', country: 'NL' },
}

let picked: KvkProfile | null = null
function Harness({ initial = '' }: { initial?: string }) {
  const [value, setValue] = useState(initial)
  return (
    <>
      <label htmlFor="name">Company name</label>
      <KvkNameInput id="name" value={value} onChange={setValue} onPick={p => { picked = p; setValue(p.name) }} />
    </>
  )
}

const type = (text: string) => fireEvent.change(screen.getByLabelText('Company name'), { target: { value: text } })
// Lets the debounce run out and the mocked request settle.
async function wait(ms: number) {
  await act(async () => { vi.advanceTimersByTime(ms) })
  await act(async () => {})
}

beforeEach(() => {
  vi.useFakeTimers()
  vi.clearAllMocks()
  forgetKvkSuggestions()
  picked = null
  availability.kvk = true
})
afterEach(() => vi.useRealTimers())

describe('KvkNameInput', () => {
  it('is a plain field that never searches while KVK lookups are off', async () => {
    availability.kvk = false
    render(<Harness />)

    expect(screen.queryByRole('combobox')).not.toBeInTheDocument()
    type('Example shop')
    await wait(1000)
    expect(api.searchKvk).not.toHaveBeenCalled()
  })

  it('searches once typing pauses, from three characters on', async () => {
    vi.mocked(api.searchKvk).mockResolvedValue([result(1)])
    render(<Harness />)

    type('Ex')
    await wait(1000)
    expect(api.searchKvk).not.toHaveBeenCalled()

    type('Exa'); await wait(100)
    type('Exam'); await wait(100)
    type('Examp'); await wait(299)
    expect(api.searchKvk).not.toHaveBeenCalled()
    await wait(1)
    expect(api.searchKvk).toHaveBeenCalledTimes(1)
    expect(api.searchKvk).toHaveBeenCalledWith('tok', 'Examp')
    expect(screen.getByRole('combobox')).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByRole('option', { name: /Example 1 B.V./ })).toBeInTheDocument()
  })

  it('does not search the name a form opened with', async () => {
    render(<Harness initial="Example shop" />)
    await wait(1000)
    expect(api.searchKvk).not.toHaveBeenCalled()
  })

  it('shows at most eight matches; choosing one by keyboard fills it in and stops searching', async () => {
    vi.mocked(api.searchKvk).mockResolvedValue(Array.from({ length: 10 }, (_, i) => result(i + 1)))
    vi.mocked(api.getKvkProfile).mockResolvedValue(profile)
    render(<Harness />)

    type('Example'); await wait(300)
    expect(screen.getAllByRole('option')).toHaveLength(8)
    const input = screen.getByRole('combobox')
    fireEvent.keyDown(input, { key: 'ArrowDown' })
    expect(screen.getByRole('option', { name: /Example 2 B.V./ })).toHaveAttribute('aria-selected', 'true')
    expect(input).toHaveAttribute('aria-activedescendant', screen.getByRole('option', { name: /Example 2 B.V./ }).id)
    fireEvent.keyDown(input, { key: 'Enter' })
    await wait(0)

    expect(api.getKvkProfile).toHaveBeenCalledWith('tok', '10000002', '100000000002')
    expect(picked).toEqual(profile)
    expect(input).toHaveValue('Example 2 B.V.')
    expect(screen.queryByRole('listbox')).not.toBeInTheDocument()
    await wait(1000)
    expect(api.searchKvk).toHaveBeenCalledTimes(1)
  })

  it('chooses with the mouse and closes on Escape', async () => {
    vi.mocked(api.searchKvk).mockResolvedValue([result(1), result(2)])
    vi.mocked(api.getKvkProfile).mockResolvedValue(profile)
    render(<Harness />)

    type('Example'); await wait(300)
    fireEvent.keyDown(screen.getByRole('combobox'), { key: 'Escape' })
    expect(screen.queryByRole('listbox')).not.toBeInTheDocument()

    type('Example 2'); await wait(300)
    fireEvent.mouseDown(screen.getByRole('option', { name: /Example 2 B.V./ }))
    await wait(0)
    expect(picked).toEqual(profile)
  })

  it('ignores an answer that arrives after a newer search', async () => {
    let answerFirst: (r: KvkResult[]) => void = () => {}
    vi.mocked(api.searchKvk)
      .mockImplementationOnce(() => new Promise(res => { answerFirst = res }))
      .mockResolvedValueOnce([result(2, 'Newer B.V.')])
    render(<Harness />)

    type('Exam'); await wait(300)
    type('Example'); await wait(300)
    expect(screen.getByRole('option', { name: /Newer B.V./ })).toBeInTheDocument()
    await act(async () => { answerFirst([result(1, 'Older B.V.')]) })

    expect(screen.queryByRole('option', { name: /Older B.V./ })).not.toBeInTheDocument()
    expect(screen.getByRole('option', { name: /Newer B.V./ })).toBeInTheDocument()
  })

  it('asks KVK only once for the same text', async () => {
    vi.mocked(api.searchKvk).mockResolvedValue([result(1)])
    render(<Harness />)

    type('Example'); await wait(300)
    type('Example '); await wait(300)
    type('Example'); await wait(300)
    expect(api.searchKvk).toHaveBeenCalledTimes(1)
  })

  it('goes quiet for a while when KVK is busy or blocks searches', async () => {
    vi.mocked(api.searchKvk).mockRejectedValue(new CodedApiError('KVK_RATE_LIMITED', 'slow down'))
    render(<Harness />)

    type('Example'); await wait(300)
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(screen.getByText('KVK suggestions are paused for a moment.')).toBeInTheDocument()

    type('Example shop'); await wait(300)
    type('Example shop two'); await wait(30_000)
    expect(api.searchKvk).toHaveBeenCalledTimes(1)
  })

  it('drops a business still loading when the name is changed, and stops showing it loading', async () => {
    let answer: (p: KvkProfile) => void = () => {}
    vi.mocked(api.searchKvk).mockResolvedValue([result(2)])
    vi.mocked(api.getKvkProfile).mockImplementationOnce(() => new Promise(res => { answer = res }))
    render(<Harness />)

    type('Example'); await wait(300)
    fireEvent.mouseDown(screen.getByRole('option', { name: /Example 2 B.V./ }))
    expect(screen.getByLabelText('Loading details')).toBeInTheDocument()
    type('Example other'); await wait(0)
    await act(async () => { answer(profile) })

    expect(picked).toBeNull()
    expect(screen.getByLabelText('Company name')).toHaveValue('Example other')
    expect(screen.queryByLabelText('Loading details')).not.toBeInTheDocument()
  })

  it('says quietly when a search fails for another reason', async () => {
    vi.mocked(api.searchKvk).mockRejectedValue(new Error('network down'))
    render(<Harness />)

    type('Example'); await wait(300)
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('Could not search the KVK register.')
  })

  it('closes the old suggestions when the name changes during a pause', async () => {
    vi.mocked(api.searchKvk)
      .mockResolvedValueOnce([result(1)])
      .mockRejectedValueOnce(new CodedApiError('KVK_RATE_LIMITED', 'slow down'))
    render(<Harness />)

    type('Example'); await wait(300)
    type('Example shop'); await wait(300)
    type('Example'); await wait(0)
    expect(screen.getByRole('option', { name: /Example 1 B.V./ })).toBeInTheDocument()
    type('Example new'); await wait(300)
    expect(screen.queryByRole('option')).not.toBeInTheDocument()
    expect(api.searchKvk).toHaveBeenCalledTimes(2)
  })
})

