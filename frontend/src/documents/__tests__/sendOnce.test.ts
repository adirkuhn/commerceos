import { describe, expect, it } from 'vitest'
import { CodedApiError } from '../../api/codedApiError'
import { newSendKey, sentOrThrow } from '../sendOnce'

describe('send once', () => {
  it('gives each action its own key', () => {
    const a = newSendKey()
    expect(a).toMatch(/^[0-9a-f-]{36}$/)
    expect(newSendKey()).not.toBe(a)
  })

  it('treats a send whose email failed as an error, so a repeat of a failed action is not taken for success', () => {
    expect(sentOrThrow({ state: 'sent' as const }, 'DOCUMENT_SEND_FAILED')).toEqual({ state: 'sent' })
    expect(() => sentOrThrow({ state: 'failed' as const }, 'DOCUMENT_SEND_FAILED')).toThrow(CodedApiError)
  })
})
