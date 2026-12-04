import { codedRequest } from '../settings/codedRequest'
import { CodedApiError } from '../api/codedApiError'
import { appEnv } from '../config/appEnv'
import type {
  BankAccount, BankAccountInput, BankImport, BankRule, BankRuleInput, BankTransaction, BankTransactionInput, CsvMapping,
  ImportPreview, LinkInput, Matches, PaidLink, Payout, Suggestions, TransactionFilter, TransactionPage,
} from './types'

const api = () => appEnv().VITE_API_BASE_URL
const account = (id: string) => `${api()}/bank-accounts/${encodeURIComponent(id)}`
const transaction = (id: string) => `${api()}/bank-transactions/${encodeURIComponent(id)}`

export function listAccounts(token: string): Promise<BankAccount[]> {
  return codedRequest<BankAccount[]>('GET', `${api()}/bank-accounts`, token)
}

export function getAccount(token: string, id: string): Promise<BankAccount> {
  return codedRequest<BankAccount>('GET', account(id), token)
}

export function createAccount(token: string, input: BankAccountInput): Promise<BankAccount> {
  return codedRequest<BankAccount>('POST', `${api()}/bank-accounts`, token, input)
}

export function updateAccount(token: string, id: string, input: BankAccountInput): Promise<BankAccount> {
  return codedRequest<BankAccount>('PUT', account(id), token, input)
}

export function deleteAccount(token: string, id: string): Promise<void> {
  return codedRequest<void>('DELETE', account(id), token)
}

/** A page of transactions with the total, newest first. */
export async function listTransactions(token: string, filter: TransactionFilter): Promise<TransactionPage> {
  const params = new URLSearchParams()
  for (const [k, v] of Object.entries(filter)) if (v !== undefined && v !== '') params.set(k, String(v))
  const res = await fetch(`${api()}/bank-transactions?${params}`, { headers: { Authorization: `Bearer ${token}` } })
  const envelope = await res.json().catch(() => null)
  if (!res.ok || envelope?.error) throw CodedApiError.fromEnvelope(envelope?.error ?? null, res.status)
  return { data: envelope.data, meta: envelope.meta }
}

export function createTransaction(token: string, accountId: string, input: BankTransactionInput): Promise<BankTransaction> {
  return codedRequest<BankTransaction>('POST', `${account(accountId)}/transactions`, token, input)
}

export function updateTransaction(token: string, id: string, input: BankTransactionInput): Promise<BankTransaction> {
  return codedRequest<BankTransaction>('PUT', transaction(id), token, input)
}

export function deleteTransaction(token: string, id: string): Promise<void> {
  return codedRequest<void>('DELETE', transaction(id), token)
}

export function listImports(token: string, accountId: string): Promise<BankImport[]> {
  return codedRequest<BankImport[]>('GET', `${account(accountId)}/imports`, token)
}

/** Removes an import and the transactions it brought in. */
export function undoImport(token: string, id: string): Promise<void> {
  return codedRequest<void>('DELETE', `${api()}/bank-imports/${encodeURIComponent(id)}`, token)
}

export function getMapping(token: string, accountId: string): Promise<CsvMapping | null> {
  return codedRequest<CsvMapping | null>('GET', `${account(accountId)}/csv-mapping`, token)
}

export function saveMapping(token: string, accountId: string, mapping: CsvMapping): Promise<CsvMapping> {
  return codedRequest<CsvMapping>('PUT', `${account(accountId)}/csv-mapping`, token, mapping)
}

async function formRequest<T>(url: string, token: string, file: File, accountId: string): Promise<T> {
  const form = new FormData()
  form.set('file', file)
  if (accountId) form.set('account_id', accountId)
  const res = await fetch(url, { method: 'POST', headers: { Authorization: `Bearer ${token}` }, body: form })
  const envelope = await res.json().catch(() => null)
  if (!res.ok || envelope?.error) throw CodedApiError.fromEnvelope(envelope?.error ?? null, res.status)
  return envelope.data as T
}

/** Says what a file is; a CSV to map comes with its first rows. */
export function previewStatement(token: string, file: File, accountId: string): Promise<ImportPreview> {
  return formRequest<ImportPreview>(`${api()}/bank-imports/preview`, token, file, accountId)
}

/** Reads a statement into the account it names, or into accountId. */
export function importStatement(token: string, file: File, accountId: string): Promise<BankImport[]> {
  return formRequest<BankImport[]>(`${api()}/bank-imports`, token, file, accountId)
}

export function getTransaction(token: string, id: string): Promise<BankTransaction> {
  return codedRequest<BankTransaction>('GET', transaction(id), token)
}

export function getMatches(token: string, id: string): Promise<Matches> {
  return codedRequest<Matches>('GET', `${transaction(id)}/matches`, token)
}

/** Matches (part of) a transaction; without an amount as much as fits. */
export function linkTransaction(token: string, id: string, input: LinkInput): Promise<Matches> {
  return codedRequest<Matches>('POST', `${transaction(id)}/matches`, token, input)
}

/** Undoes a match with an invoice or document: the payment it made goes. */
export function unlinkPayment(token: string, id: string, paymentId: string): Promise<Matches> {
  return codedRequest<Matches>('DELETE', `${transaction(id)}/matches/payments/${encodeURIComponent(paymentId)}`, token)
}

export function unlinkAllocation(token: string, id: string, allocationId: string): Promise<Matches> {
  return codedRequest<Matches>('DELETE', `${transaction(id)}/matches/allocations/${encodeURIComponent(allocationId)}`, token)
}

export function getSuggestions(token: string, id: string): Promise<Suggestions> {
  return codedRequest<Suggestions>('GET', `${transaction(id)}/suggestions`, token)
}

export function getPayout(token: string, id: string, providerAccountId: string): Promise<Payout> {
  return codedRequest<Payout>('GET', `${transaction(id)}/payout?account_id=${encodeURIComponent(providerAccountId)}`, token)
}

/** Which bank transaction made each payment; payments typed in are left out. */
export function listPaidLinks(token: string, paymentIds: string[]): Promise<PaidLink[]> {
  if (paymentIds.length === 0) return Promise.resolve([])
  return codedRequest<PaidLink[]>('GET', `${api()}/bank-paid-links?payment_ids=${encodeURIComponent(paymentIds.join(','))}`, token)
}

export function listRules(token: string): Promise<BankRule[]> {
  return codedRequest<BankRule[]>('GET', `${api()}/bank-rules`, token)
}

export function createRule(token: string, input: BankRuleInput): Promise<BankRule> {
  return codedRequest<BankRule>('POST', `${api()}/bank-rules`, token, input)
}

export function updateRule(token: string, id: string, input: BankRuleInput): Promise<BankRule> {
  return codedRequest<BankRule>('PUT', `${api()}/bank-rules/${encodeURIComponent(id)}`, token, input)
}

export function deleteRule(token: string, id: string): Promise<void> {
  return codedRequest<void>('DELETE', `${api()}/bank-rules/${encodeURIComponent(id)}`, token)
}
