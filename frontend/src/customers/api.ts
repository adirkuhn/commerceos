import type { CompanyNameCandidate, ContactChange, ContactPerson, ContactPersonInput, Customer, CustomerInput, DocumentLanguage, ShippingAddress, ShippingAddressInput, WhatsAppMessage, APIResponse, TrackingChannel, EmailChange } from './types'
import { CodedApiError } from '../api/codedApiError'
import { appEnv } from '../config/appEnv'
import { saved } from '../entities/entityCache'
import type { DuplicatePair, PartySummary } from '../dedupe/types'

function base(): string {
  return `${appEnv().VITE_API_BASE_URL}/customers`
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

export function listCustomers(token: string): Promise<Customer[]> {
  return request<Customer[]>(`${base()}`, { method: 'GET' }, token)
}

export function getCustomer(token: string, id: string): Promise<Customer> {
  return request<Customer>(`${base()}/${id}`, { method: 'GET' }, token)
}

export function createCustomer(token: string, input: CustomerInput): Promise<Customer> {
  return request<Customer>(`${base()}`, { method: 'POST', body: JSON.stringify(input) }, token)
}

export function updateCustomer(token: string, id: string, input: CustomerInput): Promise<Customer> {
  return saved('customer', id)(request<Customer>(`${base()}/${id}`, { method: 'PATCH', body: JSON.stringify(input) }, token))
}

export function deleteCustomer(token: string, id: string): Promise<null> {
  return saved('customer', id)(request<null>(`${base()}/${id}`, { method: 'DELETE' }, token))
}

// Customers that look stored twice, with what they share (read-only).
export function listCustomerDuplicates(token: string): Promise<DuplicatePair<PartySummary>[]> {
  return request<DuplicatePair<PartySummary>[]>(`${base()}/duplicates`, { method: 'GET' }, token)
}

// Folds the customer duplicateId into keepId, which it returns.
export function mergeCustomers(token: string, keepId: string, duplicateId: string): Promise<Customer> {
  return saved('customer', keepId)(request<Customer>(`${base()}/${keepId}/merge`,
    { method: 'POST', body: JSON.stringify({ duplicate_id: duplicateId }) }, token))
}

// Customers whose billing company could become their company name (the
// repair's dry run; changes nothing).
export function listCompanyNamesFromBilling(token: string): Promise<CompanyNameCandidate[]> {
  return request<CompanyNameCandidate[]>(`${base()}/company-names-from-billing`, { method: 'GET' }, token)
}

// Gives the chosen customers their billing company as company name; returns
// the ones filled. Their type stays as it is.
export function fillCompanyNamesFromBilling(token: string, customerIds: string[]): Promise<CompanyNameCandidate[]> {
  return request<CompanyNameCandidate[]>(`${base()}/company-names-from-billing`,
    { method: 'POST', body: JSON.stringify({ customer_ids: customerIds }) }, token)
}

export function listCustomerWhatsAppMessages(token: string, id: string): Promise<WhatsAppMessage[]> {
  return request<WhatsAppMessage[]>(`${base()}/${id}/whatsapp-messages`, { method: 'GET' }, token)
}

export function listContactPersons(token: string, customerId: string): Promise<ContactPerson[]> {
  return request<ContactPerson[]>(`${base()}/${customerId}/contact-persons`, { method: 'GET' }, token)
}

export function addContactPerson(token: string, customerId: string, input: ContactPersonInput): Promise<ContactPerson> {
  return request<ContactPerson>(`${base()}/${customerId}/contact-persons`, { method: 'POST', body: JSON.stringify(input) }, token)
}

export function updateContactPerson(token: string, customerId: string, id: string, input: ContactPersonInput): Promise<ContactPerson> {
  return request<ContactPerson>(`${base()}/${customerId}/contact-persons/${id}`, { method: 'PATCH', body: JSON.stringify(input) }, token)
}

export function removeContactPerson(token: string, customerId: string, id: string): Promise<null> {
  return request<null>(`${base()}/${customerId}/contact-persons/${id}`, { method: 'DELETE' }, token)
}

export function listShippingAddresses(token: string, customerId: string): Promise<ShippingAddress[]> {
  return request<ShippingAddress[]>(`${base()}/${customerId}/shipping-addresses`, { method: 'GET' }, token)
}

export function addShippingAddress(token: string, customerId: string, input: ShippingAddressInput): Promise<ShippingAddress> {
  return request<ShippingAddress>(`${base()}/${customerId}/shipping-addresses`, { method: 'POST', body: JSON.stringify(input) }, token)
}

export function updateShippingAddress(token: string, customerId: string, id: string, input: ShippingAddressInput): Promise<ShippingAddress> {
  return request<ShippingAddress>(`${base()}/${customerId}/shipping-addresses/${id}`, { method: 'PATCH', body: JSON.stringify(input) }, token)
}

export function removeShippingAddress(token: string, customerId: string, id: string): Promise<null> {
  return request<null>(`${base()}/${customerId}/shipping-addresses/${id}`, { method: 'DELETE' }, token)
}

// Returns the customer's addresses with the new default.
export function setDefaultShippingAddress(token: string, customerId: string, id: string): Promise<ShippingAddress[]> {
  return request<ShippingAddress[]>(`${base()}/${customerId}/shipping-addresses/${id}/default`, { method: 'PUT' }, token)
}

// Gives each of ids language ('' = none set); returns the customers whose
// language changed.
export function setCustomerLanguages(token: string, ids: string[], language: DocumentLanguage): Promise<{ customer_ids: string[] }> {
  return request<{ customer_ids: string[] }>(`${base()}/bulk/language`,
    { method: 'POST', body: JSON.stringify({ customer_ids: ids, language }) }, token)
}

// setContactPreference sets how the customer is told about shipments (#344).
export function setContactPreference(token: string, id: string, trackingChannel: TrackingChannel): Promise<Customer> {
  return request<Customer>(`${base()}/${id}/contact-preference`, { method: 'PUT', body: JSON.stringify({ tracking_channel: trackingChannel }) }, token)
}

// A confirmation of the customer's WhatsApp number (#344).
export interface PhoneVerification { id: string; phone: string; expires_at: string }
export interface PhoneLink { id: string; url: string; text: string; expires_at: string }

// createPhoneLink makes a link the customer opens on their phone and sends.
export function createPhoneLink(token: string, id: string): Promise<PhoneLink> {
  return request<PhoneLink>(`${base()}/${id}/whatsapp-links`, { method: 'POST' }, token)
}

// sendPhoneCode sends a one-time code by WhatsApp to phone.
export function sendPhoneCode(token: string, id: string, phone: string): Promise<PhoneVerification> {
  return request<PhoneVerification>(`${base()}/${id}/whatsapp-verifications`, { method: 'POST', body: JSON.stringify({ phone }) }, token)
}

// confirmPhone confirms the number with the code the customer got.
export function confirmPhone(token: string, id: string, verificationId: string, code: string): Promise<Customer> {
  return request<Customer>(`${base()}/${id}/whatsapp-verifications/${verificationId}/confirm`, { method: 'POST', body: JSON.stringify({ code }) }, token)
}

// stopWhatsApp stops WhatsApp messages to the customer.
export function stopWhatsApp(token: string, id: string): Promise<Customer> {
  return request<Customer>(`${base()}/${id}/whatsapp/stop`, { method: 'POST' }, token)
}

// requestEmailChange asks for the customer's email to change: a
// confirmation link goes to the new address (#344).
export function requestEmailChange(token: string, id: string, email: string): Promise<EmailChange> {
  return request<EmailChange>(`${base()}/${id}/email-changes`, { method: 'POST', body: JSON.stringify({ email }) }, token)
}

// listEmailChanges is the customer's email change requests, newest first.
export function listEmailChanges(token: string, id: string): Promise<EmailChange[]> {
  return request<EmailChange[]>(`${base()}/${id}/email-changes`, { method: 'GET' }, token)
}

// getEmailChange is one request, by its own id (its page and hover card).
export function getEmailChange(token: string, changeId: string): Promise<EmailChange> {
  return request<EmailChange>(`${appEnv().VITE_API_BASE_URL}/email-changes/${changeId}`, { method: 'GET' }, token)
}

export function approveEmailChange(token: string, customerId: string, changeId: string): Promise<EmailChange> {
  return request<EmailChange>(`${base()}/${customerId}/email-changes/${changeId}/approve`, { method: 'POST' }, token)
}

export function refuseEmailChange(token: string, customerId: string, changeId: string, reason: string): Promise<EmailChange> {
  return request<EmailChange>(`${base()}/${customerId}/email-changes/${changeId}/refuse`, { method: 'POST', body: JSON.stringify({ reason }) }, token)
}

// listContactChanges is the customer's contact history, newest first.
export function listContactChanges(token: string, id: string): Promise<ContactChange[]> {
  return request<ContactChange[]>(`${base()}/${id}/contact-changes`, { method: 'GET' }, token)
}
