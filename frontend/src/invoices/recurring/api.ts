import { appEnv } from '../../config/appEnv'
import { codedRequest } from '../../settings/codedRequest'
import type { RecurringInput, RecurringInvoice } from './types'

const base = () => `${appEnv().VITE_API_BASE_URL}/recurring-invoices`

export const listRecurring = (token: string) => codedRequest<RecurringInvoice[] | null>('GET', base(), token).then(l => l ?? [])
export const getRecurring = (token: string, id: string) => codedRequest<RecurringInvoice>('GET', `${base()}/${encodeURIComponent(id)}`, token)
export const createRecurring = (token: string, input: RecurringInput) => codedRequest<RecurringInvoice>('POST', base(), token, input)
export const updateRecurring = (token: string, id: string, input: RecurringInput) =>
  codedRequest<RecurringInvoice>('PUT', `${base()}/${encodeURIComponent(id)}`, token, input)
export const deleteRecurring = (token: string, id: string) => codedRequest<null>('DELETE', `${base()}/${encodeURIComponent(id)}`, token)
export const setRecurringActive = (token: string, id: string, active: boolean) =>
  codedRequest<RecurringInvoice>('PUT', `${base()}/${encodeURIComponent(id)}/active`, token, { active })
