import { CodedApiError } from '../api/codedApiError'

// Where a send stands; the server reads it from when it was planned,
// taken for sending, and ended. unknown: taken a while ago and never
// ended -- it may or may not have gone, and is never sent again by itself.
export type SendState = 'planned' | 'sending' | 'unknown' | 'sent' | 'failed' | 'cancelled'

/** A new idempotency key: one user action (a click, a bulk run) sends once. */
export function newSendKey(): string {
  return crypto.randomUUID()
}

/**
 * The send the server answered with; one whose email failed is an error.
 * A repeat of an action (its idempotency key) gets its first send back,
 * which may be one that failed.
 */
export function sentOrThrow<S extends { state?: SendState }>(send: S, code: string): S {
  if (send.state === 'failed') throw new CodedApiError(code, 'the email could not be sent')
  return send
}
