import type {
  MessageTemplate, CreateMessageTemplateInput, UpdateMessageTemplateInput,
  MessageTrigger, PreviewTemplateInput, TemplatePreview, MessageTemplateDefault,
  SentEmail, SentEmailFilter, SentEmailList, SentEmailSettings, ReadReceiptSettings, ReadReceiptSettingsInput, TrackingSettings,
  EmailLook, UpdateEmailLookInput,
  AutomationRule, CreateAutomationRuleInput, UpdateAutomationRuleInput,
  APIResponse,
} from './types'
import { CodedApiError } from '../api/codedApiError'
import { appEnv } from '../config/appEnv'

function apiBase(): string {
  return appEnv().VITE_API_BASE_URL
}

function base(): string {
  return `${apiBase()}/message-templates`
}

function rulesBase(): string {
  return `${apiBase()}/automation-rules`
}

async function request<T>(
  path: string,
  options: RequestInit,
  token: string,
): Promise<T> {
  const res = await fetch(path, {
    ...options,
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${token}`,
      ...options.headers,
    },
  })
  const body: APIResponse<T> = await res.json()
  if (!res.ok || body.error) {
    throw CodedApiError.fromEnvelope(body.error, res.status)
  }
  return body.data as T
}

export function listMessageTemplates(token: string): Promise<MessageTemplate[]> {
  return request<MessageTemplate[]>(`${base()}`, { method: 'GET' }, token)
}

export function createMessageTemplate(token: string, input: CreateMessageTemplateInput): Promise<MessageTemplate> {
  return request<MessageTemplate>(`${base()}`, { method: 'POST', body: JSON.stringify(input) }, token)
}

export function updateMessageTemplate(token: string, id: string, input: UpdateMessageTemplateInput): Promise<MessageTemplate> {
  return request<MessageTemplate>(`${base()}/${id}`, { method: 'PATCH', body: JSON.stringify(input) }, token)
}

export function deleteMessageTemplate(token: string, id: string): Promise<null> {
  return request<null>(`${base()}/${id}`, { method: 'DELETE' }, token)
}

export function resetMessageTemplate(token: string, id: string): Promise<MessageTemplate> {
  return request<MessageTemplate>(`${base()}/${id}/reset`, { method: 'POST' }, token)
}

export function listMessageTemplateDefaults(token: string): Promise<MessageTemplateDefault[]> {
  return request<MessageTemplateDefault[]>(`${apiBase()}/message-template-defaults`, { method: 'GET' }, token)
}

export function listAutomationRules(token: string): Promise<AutomationRule[]> {
  return request<AutomationRule[]>(`${rulesBase()}`, { method: 'GET' }, token)
}

export function createAutomationRule(token: string, input: CreateAutomationRuleInput): Promise<AutomationRule> {
  return request<AutomationRule>(`${rulesBase()}`, { method: 'POST', body: JSON.stringify(input) }, token)
}

export function updateAutomationRule(token: string, id: string, input: UpdateAutomationRuleInput): Promise<AutomationRule> {
  return request<AutomationRule>(`${rulesBase()}/${id}`, { method: 'PATCH', body: JSON.stringify(input) }, token)
}

export function deleteAutomationRule(token: string, id: string): Promise<null> {
  return request<null>(`${rulesBase()}/${id}`, { method: 'DELETE' }, token)
}

export function listMessageTriggers(token: string): Promise<MessageTrigger[]> {
  return request<MessageTrigger[]>(`${apiBase()}/message-triggers`, { method: 'GET' }, token)
}

export function previewMessageTemplate(token: string, input: PreviewTemplateInput): Promise<TemplatePreview> {
  return request<TemplatePreview>(`${base()}/preview`, { method: 'POST', body: JSON.stringify(input) }, token)
}

// uploadMessageTemplateImage stores an image (logo, banner) for templates
// and returns its public URL.
export async function uploadMessageTemplateImage(token: string, file: File): Promise<string> {
  const form = new FormData()
  form.append('file', file)
  const res = await fetch(`${base()}/images`, { method: 'POST', headers: { Authorization: `Bearer ${token}` }, body: form })
  const body: APIResponse<{ url: string }> = await res.json()
  if (!res.ok || body.error || !body.data) throw CodedApiError.fromEnvelope(body.error, res.status)
  return body.data.url
}

export function listSentEmails(token: string, filter: SentEmailFilter): Promise<SentEmailList> {
  const params = new URLSearchParams()
  for (const [key, value] of Object.entries(filter)) {
    if (value !== undefined && value !== '') params.set(key, String(value))
  }
  const query = params.toString()
  return request<SentEmailList>(`${apiBase()}/sent-emails${query ? `?${query}` : ''}`, { method: 'GET' }, token)
}

export function getSentEmail(token: string, id: string): Promise<SentEmail> {
  return request<SentEmail>(`${apiBase()}/sent-emails/${encodeURIComponent(id)}`, { method: 'GET' }, token)
}

export function deleteSentEmail(token: string, id: string): Promise<null> {
  return request<null>(`${apiBase()}/sent-emails/${encodeURIComponent(id)}`, { method: 'DELETE' }, token)
}

export function deleteSentEmails(token: string, ids: string[]): Promise<{ deleted: number }> {
  return request<{ deleted: number }>(`${apiBase()}/sent-emails/bulk-delete`, { method: 'POST', body: JSON.stringify({ ids }) }, token)
}

// exportSentEmails reads every message sent to the customer, with its
// body, oldest first: their part of a personal data export.
export function exportSentEmails(token: string, customerId: string): Promise<SentEmail[]> {
  return request<SentEmail[]>(`${apiBase()}/sent-emails/export?customer_id=${encodeURIComponent(customerId)}`, { method: 'GET' }, token)
}

// eraseSentEmails deletes the customer's saved messages (document emails
// stay with their document) and says how many went.
export function eraseSentEmails(token: string, customerId: string): Promise<{ deleted: number }> {
  return request<{ deleted: number }>(`${apiBase()}/sent-emails/erase`, { method: 'POST', body: JSON.stringify({ customer_id: customerId }) }, token)
}

export function getSentEmailSettings(token: string): Promise<SentEmailSettings> {
  return request<SentEmailSettings>(`${apiBase()}/sent-email-settings`, { method: 'GET' }, token)
}

export function updateSentEmailSettings(token: string, settings: SentEmailSettings): Promise<SentEmailSettings> {
  return request<SentEmailSettings>(`${apiBase()}/sent-email-settings`, { method: 'PUT', body: JSON.stringify(settings) }, token)
}

export function getReadReceiptSettings(token: string): Promise<ReadReceiptSettings> {
  return request<ReadReceiptSettings>(`${apiBase()}/read-receipt-settings`, { method: 'GET' }, token)
}

export function updateReadReceiptSettings(token: string, settings: ReadReceiptSettingsInput): Promise<ReadReceiptSettings> {
  return request<ReadReceiptSettings>(`${apiBase()}/read-receipt-settings`, { method: 'PUT', body: JSON.stringify(settings) }, token)
}

// Which orders get the parcel messages (#343).
export function getTrackingSettings(token: string): Promise<TrackingSettings> {
  return request<TrackingSettings>(`${apiBase()}/tracking-settings`, { method: 'GET' }, token)
}

export function updateTrackingSettings(token: string, settings: TrackingSettings): Promise<TrackingSettings> {
  return request<TrackingSettings>(`${apiBase()}/tracking-settings`, { method: 'PUT', body: JSON.stringify(settings) }, token)
}

export function getEmailLook(token: string): Promise<EmailLook> {
  return request<EmailLook>(`${apiBase()}/email-look`, { method: 'GET' }, token)
}

export function updateEmailLook(token: string, input: UpdateEmailLookInput): Promise<EmailLook> {
  return request<EmailLook>(`${apiBase()}/email-look`, { method: 'PUT', body: JSON.stringify(input) }, token)
}

// uploadEmailLookLogo stores a PNG or JPG as the emails' logo and returns
// the look with it.
export async function uploadEmailLookLogo(token: string, file: File): Promise<EmailLook> {
  const form = new FormData()
  form.append('file', file)
  const res = await fetch(`${apiBase()}/email-look/logo`, { method: 'POST', headers: { Authorization: `Bearer ${token}` }, body: form })
  const body: APIResponse<EmailLook> = await res.json()
  if (!res.ok || body.error || !body.data) throw CodedApiError.fromEnvelope(body.error, res.status)
  return body.data
}
