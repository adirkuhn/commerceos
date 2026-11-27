// @vitest-environment jsdom
import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useAutosave } from '../useAutosave'

beforeEach(() => vi.useFakeTimers())
afterEach(() => vi.useRealTimers())

type Props = { value: { n: number } | null; baseline: string | null }

function setup(save: (v: { n: number }) => Promise<void>, initial: Props) {
  return renderHook((p: Props) => useAutosave({ ...p, save, delay: 500 }), { initialProps: initial })
}

describe('useAutosave', () => {
  it('saves a change after the delay, once', async () => {
    const save = vi.fn().mockResolvedValue(undefined)
    const { result, rerender } = setup(save, { value: { n: 1 }, baseline: JSON.stringify({ n: 1 }) })
    expect(result.current.status).toBe('idle')

    rerender({ value: { n: 2 }, baseline: JSON.stringify({ n: 1 }) })
    expect(result.current.status).toBe('pending')
    expect(save).not.toHaveBeenCalled()

    await act(async () => { await vi.advanceTimersByTimeAsync(500) })
    expect(save).toHaveBeenCalledTimes(1)
    expect(save).toHaveBeenCalledWith({ n: 2 })
    expect(result.current.status).toBe('saved')
  })

  it('waits for the typing to stop', async () => {
    const save = vi.fn().mockResolvedValue(undefined)
    const { rerender } = setup(save, { value: { n: 0 }, baseline: null })

    rerender({ value: { n: 1 }, baseline: null })
    await act(async () => { await vi.advanceTimersByTimeAsync(300) })
    rerender({ value: { n: 2 }, baseline: null })
    await act(async () => { await vi.advanceTimersByTimeAsync(300) })
    expect(save).not.toHaveBeenCalled()

    await act(async () => { await vi.advanceTimersByTimeAsync(200) })
    expect(save).toHaveBeenCalledTimes(1)
    expect(save).toHaveBeenCalledWith({ n: 2 })
  })

  it('never runs two saves at once, and saves what changed meanwhile', async () => {
    let finish: () => void = () => {}
    const save = vi.fn().mockImplementation(() => new Promise<void>(r => { finish = r }))
    const { result, rerender } = setup(save, { value: { n: 1 }, baseline: null })
    await act(async () => { await vi.advanceTimersByTimeAsync(500) })
    expect(result.current.status).toBe('saving')

    rerender({ value: { n: 2 }, baseline: null })
    await act(async () => { await vi.advanceTimersByTimeAsync(500) })
    expect(save).toHaveBeenCalledTimes(1)

    await act(async () => { finish() })
    expect(save).toHaveBeenCalledTimes(2)
    expect(save).toHaveBeenLastCalledWith({ n: 2 })
    await act(async () => { finish() })
    expect(result.current.status).toBe('saved')
  })

  it('does not save what cannot be saved yet', async () => {
    const save = vi.fn().mockResolvedValue(undefined)
    const { result } = setup(save, { value: null, baseline: null })

    await act(async () => { await vi.advanceTimersByTimeAsync(1000) })

    expect(save).not.toHaveBeenCalled()
    expect(result.current.status).toBe('idle')
  })

  it('keeps the error and tries again on the next change', async () => {
    const save = vi.fn().mockRejectedValueOnce(new Error('offline')).mockResolvedValue(undefined)
    const { result, rerender } = setup(save, { value: { n: 1 }, baseline: null })

    await act(async () => { await vi.advanceTimersByTimeAsync(500) })
    expect(result.current.status).toBe('error')
    expect(result.current.error).toEqual(new Error('offline'))

    rerender({ value: { n: 2 }, baseline: null })
    await act(async () => { await vi.advanceTimersByTimeAsync(500) })
    expect(result.current.status).toBe('saved')
    expect(result.current.error).toBeNull()
  })

  it('flush saves now and resolves once saved', async () => {
    const save = vi.fn().mockResolvedValue(undefined)
    const { result, rerender } = setup(save, { value: { n: 1 }, baseline: JSON.stringify({ n: 1 }) })
    rerender({ value: { n: 2 }, baseline: JSON.stringify({ n: 1 }) })

    await act(async () => { await result.current.flush() })

    expect(save).toHaveBeenCalledWith({ n: 2 })
    expect(result.current.status).toBe('saved')
    await act(async () => { await vi.advanceTimersByTimeAsync(1000) })
    expect(save).toHaveBeenCalledTimes(1)
  })

  it('flush throws when the save fails', async () => {
    const save = vi.fn().mockRejectedValue(new Error('nope'))
    const { result } = setup(save, { value: { n: 1 }, baseline: null })

    await act(async () => { await expect(result.current.flush()).rejects.toThrow('nope') })
  })

  it('a new baseline (the document loaded) is not a change', async () => {
    const save = vi.fn().mockResolvedValue(undefined)
    const { result, rerender } = setup(save, { value: null, baseline: null })

    rerender({ value: { n: 5 }, baseline: JSON.stringify({ n: 5 }) })
    await act(async () => { await vi.advanceTimersByTimeAsync(1000) })

    expect(save).not.toHaveBeenCalled()
    expect(result.current.status).toBe('idle')
  })
})

describe('useAutosave when the editor closes', () => {
  it('saves what is still waiting', async () => {
    const save = vi.fn().mockResolvedValue(undefined)
    const { rerender, unmount } = setup(save, { value: { n: 1 }, baseline: JSON.stringify({ n: 1 }) })
    rerender({ value: { n: 2 }, baseline: JSON.stringify({ n: 1 }) })

    unmount()
    await act(async () => { await Promise.resolve() })

    expect(save).toHaveBeenCalledWith({ n: 2 })
  })

  it('saves nothing after cancel', async () => {
    const save = vi.fn().mockResolvedValue(undefined)
    const { result, rerender, unmount } = setup(save, { value: { n: 1 }, baseline: JSON.stringify({ n: 1 }) })
    rerender({ value: { n: 2 }, baseline: JSON.stringify({ n: 1 }) })

    await act(async () => { await result.current.cancel() })
    unmount()
    await act(async () => { await vi.advanceTimersByTimeAsync(1000) })

    expect(save).not.toHaveBeenCalled()
  })
})
