import { afterEach, describe, expect, it, vi } from 'vitest'
import { CACHE_TTL_MS, cached, invalidateEntity, forgetAll, saved } from '../entityCache'

describe('entity summary cache', () => {
  afterEach(() => { forgetAll(); vi.useRealTimers() })

  it('loads a record once while it is fresh', async () => {
    const load = vi.fn().mockResolvedValue('a')
    await cached('customer:c-1', load)
    await cached('customer:c-1', load)
    expect(load).toHaveBeenCalledTimes(1)
  })

  it('loads again once the entry is older than the time to live', async () => {
    vi.useFakeTimers()
    const load = vi.fn().mockResolvedValue('a')
    await cached('customer:c-1', load)
    vi.advanceTimersByTime(CACHE_TTL_MS + 1)
    await cached('customer:c-1', load)
    expect(load).toHaveBeenCalledTimes(2)
  })

  it('forgets a record that was saved, and only that one', async () => {
    const load = vi.fn().mockResolvedValue('a')
    await cached('customer:c-1', load)
    await cached('customer:c-2', load)
    await cached('customer:c-1|stock', load)

    invalidateEntity('customer', 'c-1')
    await cached('customer:c-1', load)
    await cached('customer:c-1|stock', load)
    await cached('customer:c-2', load)

    expect(load).toHaveBeenCalledTimes(5)
  })

  it('forgets every record of a type when no id is known', async () => {
    const load = vi.fn().mockResolvedValue('a')
    await cached('product:p-1', load)
    await cached('product:p-2', load)
    invalidateEntity('product')
    await cached('product:p-1', load)
    expect(load).toHaveBeenCalledTimes(3)
  })

  it('forgets a failed load so the next card tries again', async () => {
    const load = vi.fn().mockRejectedValueOnce(new Error('down')).mockResolvedValue('a')
    await expect(cached('invoice:i-1', load)).rejects.toThrow('down')
    await expect(cached('invoice:i-1', load)).resolves.toBe('a')
  })

  it('saved() passes the result on and forgets the record', async () => {
    const load = vi.fn().mockResolvedValue('a')
    await cached('quote:q-1', load)
    await expect(saved('quote', 'q-1')(Promise.resolve(42))).resolves.toBe(42)
    await cached('quote:q-1', load)
    expect(load).toHaveBeenCalledTimes(2)
  })
})
