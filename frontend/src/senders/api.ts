import { appEnv } from '../config/appEnv'
import { codedRequest } from '../settings/codedRequest'
import type { SenderIdentity, SenderIdentityInput } from './types'

const base = () => `${appEnv().VITE_API_BASE_URL}/sender-identities`

/** The shop's sender identities by trading name, archived ones too. */
export const listSenderIdentities = (token: string) =>
  codedRequest<SenderIdentity[] | null>('GET', base(), token).then(l => l ?? [])
export const createSenderIdentity = (token: string, input: SenderIdentityInput) =>
  codedRequest<SenderIdentity>('POST', base(), token, input)
/** Replaces an identity's details; send the logo again to keep it. */
export const updateSenderIdentity = (token: string, id: string, input: SenderIdentityInput) =>
  codedRequest<SenderIdentity>('PUT', `${base()}/${encodeURIComponent(id)}`, token, input)
/** Puts an identity away: nothing new picks it; documents that did keep it. */
export const archiveSenderIdentity = (token: string, id: string) =>
  codedRequest<SenderIdentity>('POST', `${base()}/${encodeURIComponent(id)}/archive`, token)
export const restoreSenderIdentity = (token: string, id: string) =>
  codedRequest<SenderIdentity>('POST', `${base()}/${encodeURIComponent(id)}/restore`, token)

const api = () => appEnv().VITE_API_BASE_URL
const pick = (identityId: string | null) => ({ sender_identity_id: identityId })

/** Picks the sender identity a draft invoice goes out as; null follows its workflow's. */
export const setInvoiceSender = (token: string, invoiceId: string, identityId: string | null) =>
  codedRequest<unknown>('PUT', `${api()}/invoices/${encodeURIComponent(invoiceId)}/sender-identity`, token, pick(identityId))
/** Picks the sender identity a draft quote goes out as; null follows its workflow's. */
export const setQuoteSender = (token: string, quoteId: string, identityId: string | null) =>
  codedRequest<unknown>('PUT', `${api()}/quotes/${encodeURIComponent(quoteId)}/sender-identity`, token, pick(identityId))
/** Picks the sender identity an order confirmation goes out as; null follows its workflow's. */
export const setSalesOrderSender = (token: string, orderId: string, identityId: string | null) =>
  codedRequest<null>('PUT', `${api()}/sales-orders/${encodeURIComponent(orderId)}/sender-identity`, token, pick(identityId))
/** Picks the sender identity a workflow's documents go out as; null is the company profile. */
export const setWorkflowSender = (token: string, workflowId: string, identityId: string | null) =>
  codedRequest<unknown>('PUT', `${api()}/invoice-workflows/${encodeURIComponent(workflowId)}/sender-identity`, token, pick(identityId))
