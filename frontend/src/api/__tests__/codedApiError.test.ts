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

  // #250: an unknown route or a wrong method answers in the envelope too,
  // so the client keeps its code and shows it translated.
  it.each([
    [404, 'NOT_FOUND', 'no such route', 'Not found. It may have been deleted.'],
    [405, 'METHOD_NOT_ALLOWED', 'method not allowed for this route', 'This action isn’t available here.'],
  ])('keeps the code of a %i route envelope', (status, code, message, text) => {
    const err = CodedApiError.fromEnvelope({ code, message }, status)
    expect(err.code).toBe(code)
    expect(err.message).toBe(message)
    expect(apiErrorText(err)).toBe(text)
  })

  it('falls back to the HTTP status when the body has no envelope', () => {
    const err = CodedApiError.fromEnvelope(undefined, 400)
    expect(err.code).toBe('HTTP_ERROR')
    expect(err.message).toBe('HTTP 400')
    expect(err.detail).toBeUndefined()
  })
})
