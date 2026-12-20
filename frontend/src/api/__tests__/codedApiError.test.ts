import { describe, it, expect } from 'vitest'
import { CodedApiError } from '../codedApiError'
import { apiErrorText } from '../apiErrorText'

describe('CodedApiError.fromEnvelope', () => {
  // #247: a request the API contract refuses answers 400 in the standard
  // envelope, with the field and the reason in detail -- not "HTTP 400".
  it('keeps a contract refusal’s VALIDATION_ERROR code and its detail', () => {
    const err = CodedApiError.fromEnvelope({
      code: 'VALIDATION_ERROR',
      message: 'request does not match the API contract',
      detail: '/image_asset_id: property "image_asset_id" is missing',
    }, 400)

    expect(err.code).toBe('VALIDATION_ERROR')
    expect(err.message).toBe('request does not match the API contract')
    expect(err.detail).toBe('/image_asset_id: property "image_asset_id" is missing')
    expect(apiErrorText(err)).toBe('Please check the details you entered. (/image_asset_id: property "image_asset_id" is missing)')
  })

  it('falls back to the HTTP status when the body has no envelope', () => {
    const err = CodedApiError.fromEnvelope(undefined, 400)
    expect(err.code).toBe('HTTP_ERROR')
    expect(err.message).toBe('HTTP 400')
    expect(err.detail).toBeUndefined()
  })
})
