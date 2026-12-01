import { appEnv } from '../config/appEnv'
import { codedRequest } from '../settings/codedRequest'
import type { Workflow, WorkflowInput, WorkflowLanguage } from './types'

const base = () => `${appEnv().VITE_API_BASE_URL}/invoice-workflows`

/** The shop's workflows by name; the standard one is stored on first use. */
export const listWorkflows = (token: string) => codedRequest<Workflow[] | null>('GET', base(), token).then(l => l ?? [])
export const getWorkflow = (token: string, id: string) => codedRequest<Workflow>('GET', `${base()}/${encodeURIComponent(id)}`, token)
export const createWorkflow = (token: string, input: WorkflowInput) => codedRequest<Workflow>('POST', base(), token, input)
export const updateWorkflow = (token: string, id: string, input: WorkflowInput) =>
  codedRequest<Workflow>('PUT', `${base()}/${encodeURIComponent(id)}`, token, input)
export const deleteWorkflow = (token: string, id: string) => codedRequest<null>('DELETE', `${base()}/${encodeURIComponent(id)}`, token)
export const setDefaultWorkflow = (token: string, id: string) =>
  codedRequest<Workflow>('PUT', `${base()}/${encodeURIComponent(id)}/default`, token)

/** Changes the workflow's payment text in lang alone; an empty or standard text follows the standard one again. */
export const setWorkflowPaymentText = (token: string, id: string, lang: WorkflowLanguage, text: string) =>
  codedRequest<Workflow>('PUT', `${base()}/${encodeURIComponent(id)}/payment-texts/${encodeURIComponent(lang)}`, token, { text })

/** The number an invoice numbered by format would get if issued today. */
export const nextWorkflowNumber = (token: string, format: string) =>
  codedRequest<{ number: string }>('GET', `${base()}/next-number?format=${encodeURIComponent(format)}`, token).then(r => r.number)

/** text filled in with a made-up invoice of the shop's; a reminder's also says which and how late. */
export const sampleWorkflowText = (token: string, text: string, language: WorkflowLanguage, kind: 'payment' | 'reminder' = 'payment') =>
  codedRequest<{ text: string }>('POST', `${base()}/sample`, token, kind === 'payment' ? { text, language } : { text, language, kind }).then(r => r.text)
