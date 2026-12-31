// @vitest-environment jsdom
import { renderHook, waitFor } from '@testing-library/react'
import { describe, it, expect, vi } from 'vitest'
import { useSupplierEmailText } from '../useSupplierEmailText'
import type { SupplierIssueRef, SupplierIssuesEmail } from '../../types'

const a: SupplierIssueRef = { source: 'booking_scan', source_id: 'scan-1' }
const b: SupplierIssueRef = { source: 'booking_shortfall', source_id: 'line-1' }
const email = (body: string): SupplierIssuesEmail => ({ to: 'x@y.example', subject: 's', body, template_key: 'supplier_issues' })

describe('useSupplierEmailText', () => {
  it('fetches the words for the chosen issues, and again when the choice changes', async () => {
    const emailText = vi.fn(async (refs: SupplierIssueRef[]) => email(refs.map(r => r.source_id).join('+')))
    const { result, rerender } = renderHook(({ issues }) => useSupplierEmailText(emailText, issues), { initialProps: { issues: [a] } })

    await waitFor(() => expect(result.current.text?.body).toBe('scan-1'))
    rerender({ issues: [a] })
    expect(emailText).toHaveBeenCalledTimes(1)

    rerender({ issues: [a, b] })
    expect(result.current.text, 'the words of the old choice are not offered').toBeNull()
    await waitFor(() => expect(result.current.text?.body).toBe('scan-1+line-1'))
  })

  it('asks nothing with nothing chosen', () => {
    const emailText = vi.fn()
    const { result } = renderHook(() => useSupplierEmailText(emailText, []))

    expect(result.current).toEqual({ text: null, failed: false })
    expect(emailText).not.toHaveBeenCalled()
  })

  it('reports a failure', async () => {
    const { result } = renderHook(() => useSupplierEmailText(() => Promise.reject(new Error('down')), [a]))

    await waitFor(() => expect(result.current.failed).toBe(true))
    expect(result.current.text).toBeNull()
  })
})
