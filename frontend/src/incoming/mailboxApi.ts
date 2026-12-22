import { codedRequest, CodedApiError } from '../settings/codedRequest'
import { appEnv } from '../config/appEnv'

export type MailSecurity = 'tls' | 'starttls' | 'none'

/** The shop's mailbox for incoming documents, as the API shows it. */
export interface Mailbox {
  enabled: boolean
  host: string
  port: number
  security: MailSecurity
  username: string
  has_password: boolean
  folder: string
  processed_folder: string
  failures: number
  next_attempt_at?: string | null
  last_checked_at?: string | null
  last_error_code: string
}

/** What is saved or tried; a null password keeps the stored one. */
export interface MailboxInput {
  enabled: boolean
  host: string
  port: number
  security: MailSecurity
  username: string
  password: string | null
  folder: string
  processed_folder: string
}

const url = () => `${appEnv().VITE_API_BASE_URL}/incoming-mailbox`

/** The mailbox, or null while none is set up. */
export async function getMailbox(token: string): Promise<Mailbox | null> {
  try {
    return await codedRequest<Mailbox>('GET', url(), token)
  } catch (err) {
    if (err instanceof CodedApiError && err.code === 'EMAIL_IN_NOT_FOUND') return null
    throw err
  }
}

export function saveMailbox(token: string, input: MailboxInput): Promise<Mailbox> {
  return codedRequest<Mailbox>('PUT', url(), token, input)
}

export function deleteMailbox(token: string): Promise<void> {
  return codedRequest<void>('DELETE', url(), token)
}

/** Tries the settings without saving them or touching mail. */
export function testMailbox(token: string, input: MailboxInput): Promise<void> {
  return codedRequest<void>('POST', `${url()}/test`, token, input)
}

/** An address, or a whole domain with its subdomains, whose mails become no documents. */
export interface IgnoredSender {
  id: string
  sender: string
  domain: boolean
  created_at: string
}

export type SkipReason = 'ignored_sender' | 'not_a_bill'

/** A mail that became no document: marked read and moved, kept in this list for 90 days. */
export interface SkippedMail {
  from: string
  subject: string
  received_at?: string | null
  reason: SkipReason
  skipped_at: string
}

export function listIgnoredSenders(token: string): Promise<IgnoredSender[]> {
  return codedRequest<IgnoredSender[]>('GET', `${url()}/ignored-senders`, token)
}

/** Ignores an address (also "Name <a@b.com>") or a domain (b.com or @b.com). */
export function addIgnoredSender(token: string, sender: string): Promise<IgnoredSender> {
  return codedRequest<IgnoredSender>('POST', `${url()}/ignored-senders`, token, { sender })
}

export function deleteIgnoredSender(token: string, id: string): Promise<void> {
  return codedRequest<void>('DELETE', `${url()}/ignored-senders/${encodeURIComponent(id)}`, token)
}

/** The newest mails that became no document, newest first. */
export function listSkippedMails(token: string): Promise<SkippedMail[]> {
  return codedRequest<SkippedMail[]>('GET', `${url()}/skipped-mails`, token)
}
