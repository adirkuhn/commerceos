// Document layouts (backend/api/layouts/openapi.yaml).

export type LayoutStyle = 'classic' | 'modern' | 'compact'
export type LayoutFont = 'sans' | 'serif'
export type LayoutSide = 'left' | 'right'
export type LogoSide = 'left' | 'center' | 'right'
export type LogoSize = 'small' | 'medium' | 'large'
export type TextSize = 'small' | 'normal' | 'large'
export type SenderDetail = 'email' | 'phone' | 'website' | 'coc' | 'vat' | 'iban' | 'bic'
export type DocumentFact = 'due_date' | 'valid_until' | 'credits' | 'reference'

export const SENDER_DETAILS: SenderDetail[] = ['email', 'phone', 'website', 'coc', 'vat', 'iban', 'bic']
export const DOCUMENT_FACTS: DocumentFact[] = ['due_date', 'valid_until', 'credits', 'reference']

export interface LayoutLogo {
  content_type: 'image/png' | 'image/jpeg'
  // Base64.
  data: string
}

export interface LayoutInput {
  style: LayoutStyle
  accent_color: string
  font: LayoutFont
  logo_side: LogoSide
  address_side: LayoutSide
  footer: string
  logo: LayoutLogo | null
  logo_size?: LogoSize
  text_size?: TextSize
  // Left off the page; empty prints them all.
  hidden_details?: SenderDetail[]
  // Left out of the row under the title; the date always shows.
  hidden_facts?: DocumentFact[]
  hide_payment_text?: boolean
  // A SEPA payment QR code on invoices in euro that can be paid to the IBAN.
  show_payment_qr?: boolean
}

// One of the shop's named layouts for a type of document. One of each
// type's layouts is its default; a type without any prints in the
// standard layout.
export interface Layout extends LayoutInput {
  id: string
  kind: LayoutKind
  name: string
  is_default: boolean
  created_at: string
  updated_at: string
}

/** The layout with every print option set: what is not said prints as before. */
export function withOptions(input: LayoutInput): Required<LayoutInput> {
  return {
    ...input,
    logo_size: input.logo_size ?? 'medium',
    text_size: input.text_size ?? 'normal',
    hidden_details: input.hidden_details ?? [],
    hidden_facts: input.hidden_facts ?? [],
    hide_payment_text: input.hide_payment_text ?? false,
    show_payment_qr: input.show_payment_qr ?? false,
  }
}

// A type of document a layout is for; credit notes print as invoices.
export type LayoutKind = 'quote' | 'order' | 'invoice'

export const LAYOUT_KINDS: LayoutKind[] = ['quote', 'order', 'invoice']
