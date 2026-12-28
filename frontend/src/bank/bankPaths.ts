// Where the bank pages are. One account is at /bank/<id>; the query key
// MATCH_PARAM opens one of its transactions to match.
export const BANK_PATH = '/bank'
export const MATCH_PARAM = 'tx'

// What waits on the suspense account to be classified.
export const TO_CLASSIFY_PATH = `${BANK_PATH}/to-classify`

export function bankAccountPath(accountId: string): string {
  return `${BANK_PATH}/${encodeURIComponent(accountId)}`
}

// A payment provider's payout, on its own page.
export function providerPayoutPath(payoutId: string): string {
  return `${BANK_PATH}/payouts/${encodeURIComponent(payoutId)}`
}

// A transaction, open on its account's page.
export function transactionOnAccountPath(accountId: string, transactionId: string): string {
  return `${bankAccountPath(accountId)}?${MATCH_PARAM}=${encodeURIComponent(transactionId)}`
}
