import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'
import { ProposalMoney as Money } from './ProposalMoney'
import { ProposalLinesTable, ShortfallList } from './ProposalLines'
import { EntityLink } from '../entities/EntityLink'
import type {
  ConversionProposalPreview, CustomerProposalPreview, DraftState, DraftUpdateProposalPreview, InvoiceProposalPreview,
  ProposalCustomer, QuoteProposalPreview,
} from './types'

function Customer({ customer }: { customer?: ProposalCustomer | null }) {
  const { t } = useTranslation('assistant')
  return (
    <p data-testid="proposal-customer" className="text-xs text-ink-2">
      <span className="text-ink-4">{t('proposal.customer')}: </span>
      {customer ? (
        <>
          <span className="text-ink">{customer.id ? <EntityLink type="customer" id={customer.id} className="hover:underline">{customer.name}</EntityLink> : customer.name}</span>
          {customer.email && <span className="text-ink-4"> · {customer.email}</span>}
        </>
      ) : t('proposal.noCustomer')}
    </p>
  )
}

function Total({ minor, currency, testId = 'proposal-total' }: { minor: number; currency: string; testId?: string }) {
  const { t } = useTranslation('assistant')
  return (
    <p className="flex justify-end gap-2 text-xs">
      <span className="text-ink-4">{t('proposal.total')}</span>
      <span data-testid={testId} className="font-semibold tabular-nums text-ink"><Money minor={minor} currency={currency} /></span>
    </p>
  )
}

export function QuotePreview({ preview }: { preview: QuoteProposalPreview }) {
  return (
    <div className="flex flex-col gap-2">
      <p className="text-sm font-medium text-ink">{preview.name}</p>
      <Customer customer={preview.customer} />
      <PriceTerms discount={preview.discount_basis_points} inclTax={preview.prices_include_tax} currency={preview.currency_code} />
      <ProposalLinesTable lines={preview.lines} currency={preview.currency_code} showListPrice />
      <Total minor={preview.total_minor_units} currency={preview.currency_code} />
    </div>
  )
}

// The conversion's warehouse is picked here; the card sends the choice
// with the confirm.
export function ConversionPreview({ preview, warehouseId, onWarehouse, editable }: {
  preview: ConversionProposalPreview
  warehouseId: string
  onWarehouse: (id: string) => void
  editable: boolean
}) {
  const { t } = useTranslation('assistant')
  const id = `proposal-warehouse-${preview.quote_id}`
  return (
    <div className="flex flex-col gap-2">
      <p className="text-sm font-medium text-ink"><EntityLink type="quote" id={preview.quote_id} className="hover:underline">{preview.name}</EntityLink></p>
      <Customer customer={preview.customer} />
      <ProposalLinesTable lines={preview.lines} currency={preview.currency_code} showListPrice={false} />
      <Total minor={preview.total_minor_units} currency={preview.currency_code} />
      <div className="flex items-center gap-2">
        <label htmlFor={id} className="text-2xs text-ink-4 caps-label">{t('proposal.warehouse')}</label>
        <select
          id={id} value={warehouseId} onChange={e => onWarehouse(e.target.value)} disabled={!editable}
          className="px-2 py-1 text-xs rounded-lg bg-surface border border-line text-ink outline-none focus:ring-1 focus:ring-focus disabled:opacity-60"
        >
          {preview.warehouses.map(w => <option key={w.id} value={w.id}>{w.name}</option>)}
        </select>
      </div>
      {warehouseId === preview.warehouse_id
        ? <ShortfallList shortfall={preview.shortfall} />
        : <p className="text-2xs text-ink-4">{t('proposal.stockCheckedFor', { warehouse: preview.warehouses.find(w => w.id === preview.warehouse_id)?.name ?? '' })}</p>}
    </div>
  )
}

function PriceTerms({ discount, inclTax, currency }: { discount: number; inclTax: boolean; currency: string }) {
  const { t } = useTranslation('assistant')
  return (
    <p className="flex flex-wrap gap-x-3 text-2xs text-ink-4">
      {discount > 0 && <span>{t('proposal.discount', { percent: discount / 100 })}</span>}
      <span>{inclTax ? t('proposal.pricesInclTax') : t('proposal.pricesExclTax')}</span>
      <span>{currency}</span>
    </p>
  )
}

function Field({ label, value, testId }: { label: string; value: string; testId?: string }) {
  if (!value) return null
  return (
    <div className="flex gap-2 text-xs" data-testid={testId}>
      <dt className="w-28 shrink-0 text-ink-4">{label}</dt>
      <dd className="text-ink break-words min-w-0">{value}</dd>
    </div>
  )
}

function CheckLine({ testId, ok, text }: { testId: string; ok: boolean; text: string }) {
  return <p data-testid={testId} className={ok ? 'text-xs text-success' : 'text-xs text-warning'}>{text}</p>
}

function languageName(lang: string, t: TFunction<'assistant'>): string {
  switch (lang) {
    case 'en': return t('proposal.languages.en')
    case 'nl': return t('proposal.languages.nl')
    case 'pt-BR': return t('proposal.languages.pt-BR')
    default: return lang
  }
}

// A new customer as the assistant read it from what the user gave, with
// the VIES / KVK answers when the shop has those switched on.
export function CustomerPreview({ preview: c }: { preview: CustomerProposalPreview }) {
  const { t } = useTranslation('assistant')
  const a = c.address
  const address = [[a.line1, a.line2].filter(Boolean).join(', '), [a.postcode, a.city].filter(Boolean).join(' '), a.country]
    .filter(Boolean).join(', ')
  const person = [c.first_name, c.last_name].filter(Boolean).join(' ')
  return (
    <div className="flex flex-col gap-2">
      <p className="text-sm font-medium text-ink">{c.name}</p>
      <p className="text-2xs text-ink-4">{c.type === 'company' ? t('proposal.typeCompany') : t('proposal.typePrivate')}</p>
      <dl className="flex flex-col gap-1">
        {c.type === 'company' && <Field label={t('proposal.contactPerson')} value={person} />}
        <Field label={t('proposal.kvk')} value={c.kvk_number} testId="proposal-kvk" />
        <Field label={t('proposal.vat')} value={c.vat_number} testId="proposal-vat" />
        <Field label={t('proposal.email')} value={c.email} />
        <Field label={t('proposal.phone')} value={c.phone} />
        <Field label={t('proposal.address')} value={address} />
        <Field label={t('proposal.language')} value={languageName(c.language, t)} />
      </dl>
      {c.vat_check && (c.vat_check.error
        ? <CheckLine testId="proposal-vat-check" ok={false} text={t('proposal.viesFailed', { error: c.vat_check.error })} />
        : <CheckLine testId="proposal-vat-check" ok={c.vat_check.valid}
            text={c.vat_check.valid ? t('proposal.viesValid', { name: c.vat_check.name || '—' }) : t('proposal.viesInvalid')} />)}
      {c.kvk_check && (c.kvk_check.error
        ? <CheckLine testId="proposal-kvk-check" ok={false} text={t('proposal.kvkFailed', { error: c.kvk_check.error })} />
        : <CheckLine testId="proposal-kvk-check" ok={c.kvk_check.found}
            text={c.kvk_check.found ? t('proposal.kvkFound', { name: c.kvk_check.name }) : t('proposal.kvkNotFound')} />)}
    </div>
  )
}

// A draft invoice: saved as a draft on confirm, issued by the user.
export function InvoicePreview({ preview }: { preview: InvoiceProposalPreview }) {
  const { t } = useTranslation('assistant')
  return (
    <div className="flex flex-col gap-2">
      {preview.reference && <p className="text-sm font-medium text-ink">{preview.reference}</p>}
      <Customer customer={preview.customer} />
      <PriceTerms discount={preview.discount_basis_points} inclTax={preview.prices_include_tax} currency={preview.currency_code} />
      <ProposalLinesTable lines={preview.lines} currency={preview.currency_code} showListPrice />
      <Total minor={preview.total_minor_units} currency={preview.currency_code} />
      <p className="text-2xs text-ink-4">{t('proposal.invoiceDraftNote')}</p>
    </div>
  )
}

function sameLines(a: DraftState, b: DraftState): boolean {
  return JSON.stringify(a.lines) === JSON.stringify(b.lines) && a.discount_basis_points === b.discount_basis_points
}

// A change to a draft: what changes, before and after.
export function DraftUpdatePreview({ preview }: { preview: DraftUpdateProposalPreview }) {
  const { t } = useTranslation('assistant')
  const { before, after } = preview
  const customerChanged = (before.customer?.id ?? before.customer?.name ?? '') !== (after.customer?.id ?? after.customer?.name ?? '')
  const linesChanged = !sameLines(before, after)
  return (
    <div className="flex flex-col gap-3">
      {after.name && <p className="text-sm font-medium text-ink">{after.name}</p>}
      {customerChanged ? (
        <div data-testid="proposal-customer-change" className="flex flex-col gap-0.5 text-xs">
          <p><span className="text-ink-4">{t('proposal.before')}: </span><span className="line-through text-ink-3">{before.customer?.name ?? t('proposal.noCustomer')}</span></p>
          <p><span className="text-ink-4">{t('proposal.after')}: </span><span className="text-ink">{after.customer?.name ?? t('proposal.noCustomer')}</span></p>
        </div>
      ) : <Customer customer={after.customer} />}
      {linesChanged ? (
        <>
          <section className="flex flex-col gap-1 opacity-70">
            <p className="text-2xs text-ink-4 caps-label">{t('proposal.before')}</p>
            <ProposalLinesTable lines={before.lines} currency={before.currency_code} showListPrice={false} />
            <Total minor={before.total_minor_units} currency={before.currency_code} testId="proposal-total-before" />
          </section>
          <section className="flex flex-col gap-1">
            <p className="text-2xs text-ink-4 caps-label">{t('proposal.after')}</p>
            <PriceTerms discount={after.discount_basis_points} inclTax={after.prices_include_tax} currency={after.currency_code} />
            <ProposalLinesTable lines={after.lines} currency={after.currency_code} showListPrice />
            <Total minor={after.total_minor_units} currency={after.currency_code} />
          </section>
        </>
      ) : (
        <>
          <ProposalLinesTable lines={after.lines} currency={after.currency_code} showListPrice={false} />
          <Total minor={after.total_minor_units} currency={after.currency_code} />
          <p className="text-2xs text-ink-4">{t('proposal.linesUnchanged')}</p>
        </>
      )}
    </div>
  )
}
