// A shop's own extra fields (backend api/customfields).

export type CustomFieldEntity = 'customer' | 'supplier' | 'quote' | 'sales_order' | 'invoice' | 'incoming_document'
export type CustomFieldType = 'text' | 'long_text' | 'number' | 'date' | 'boolean' | 'select' | 'url' | 'email'

export const ENTITIES: CustomFieldEntity[] = ['customer', 'supplier', 'quote', 'sales_order', 'invoice', 'incoming_document']
export const TYPES: CustomFieldType[] = ['text', 'long_text', 'number', 'date', 'boolean', 'select', 'url', 'email']
export const LABEL_LANGUAGES = ['en', 'nl', 'pt-BR'] as const

/** Kinds of record whose PDF can print a field. */
export const PRINTABLE: CustomFieldEntity[] = ['quote', 'sales_order', 'invoice']

export type Labels = Partial<Record<string, string>>

export interface CustomFieldOption {
  key: string
  labels: Labels
}

export interface CustomFieldInput {
  labels: Labels
  type: CustomFieldType
  options: CustomFieldOption[] | null
  required: boolean | null
  show_on_pdf: boolean | null
}

export interface CustomFieldCreate extends CustomFieldInput {
  entity: CustomFieldEntity
  key: string
}

export interface CustomField {
  id: string
  entity: CustomFieldEntity
  key: string
  labels: Labels
  type: CustomFieldType
  options: CustomFieldOption[]
  required: boolean
  show_on_pdf: boolean
  position: number
  archived_at: string | null
  created_at: string
  updated_at: string
}

/** A value as the API carries it: text, a decimal, YYYY-MM-DD, true/false or an option key. */
export interface CustomFieldValue {
  field_id: string
  value: string
}

/** The label in lang, else English, else any. */
export function labelIn(labels: Labels, lang: string): string {
  return labels[lang] || labels.en || LABEL_LANGUAGES.map(l => labels[l]).find(Boolean) || ''
}
