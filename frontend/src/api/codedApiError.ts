// Announced on a READ_ONLY_ROLE refusal (listened to by auth/useCanWrite).
export const READ_ONLY_REFUSED = 'commerceos:read-only-refused'
const READ_ONLY_ROLE = 'READ_ONLY_ROLE'

// An API failure that keeps the envelope's error code (e.g.
// PRODUCT_HAS_HISTORY), not just its message, so a screen can react to a
// specific failure -- place it on a field, offer an alternative action, or
// show it translated (see apiErrorText). detail is an upstream provider's
// own reason, when the backend sends one.
export class CodedApiError extends Error {
  constructor(readonly code: string, message: string, readonly detail?: string) {
    super(message)
    this.name = 'CodedApiError'
  }

  // fromEnvelope builds the error from a response envelope's error object.
  // A READ_ONLY_ROLE refusal means the user's rules changed since they
  // were read: it is announced, so the actions offered are read again
  // (auth/useCanWrite, #224).
  static fromEnvelope(error: { code?: string; message?: string; detail?: string } | null | undefined, status: number): CodedApiError {
    const err = new CodedApiError(error?.code ?? 'HTTP_ERROR', error?.message ?? `HTTP ${status}`, error?.detail || undefined)
    if (err.code === READ_ONLY_ROLE && typeof window !== 'undefined') window.dispatchEvent(new Event(READ_ONLY_REFUSED))
    return err
  }
}
