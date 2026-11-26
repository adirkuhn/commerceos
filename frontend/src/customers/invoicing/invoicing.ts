import type { Customer, CustomerInvoicing } from '../types'

export function emptyInvoicing(): CustomerInvoicing {
  return { attention: '', reminder_email: '', iban: '', payment_term_days: null, language: '' }
}

export function invoicingOf(customer: Customer | null): CustomerInvoicing {
  return { ...emptyInvoicing(), ...customer?.invoicing }
}
