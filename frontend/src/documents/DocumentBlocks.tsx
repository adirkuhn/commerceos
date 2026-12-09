import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { formatRate } from '../bookkeeping/format'
import { Money } from '../format/amountVisibility'
import { useCompanyProfile } from '../settings/company/useCompanyProfile'
import { SheetTotals, TotalRow } from './DocumentSheet'
import { EntityHoverCard } from '../entities/EntityHoverCard'

// The sender at the top of the sheet: the shop's company details as they
// are printed, or a pointer to where they are filled in.
export function SenderBlock({ token }: { token: string }) {
  const { t } = useTranslation('documents')
  const { profile, loading } = useCompanyProfile(token)
  if (loading) return <div className="h-16" />
  const name = profile?.trading_name || profile?.legal_name
  if (!profile || !name) {
    return (
      <p className="text-xs text-ink-4">
        {t('sender.missing')}{' '}
        <Link to="/settings/company" className="text-accent hover:underline">{t('sender.add')}</Link>
      </p>
    )
  }
  const a = profile.address
  const ids: [string, string][] = [
    [t('sender.kvk'), profile.chamber_of_commerce], [t('sender.vat'), profile.vat_number], [t('sender.iban'), profile.iban],
  ]
  const contact = [profile.email, profile.phone, profile.website].filter(Boolean)
  return (
    <address aria-label={name} className="not-italic text-xs leading-relaxed text-ink-3 space-y-1.5">
      <span className="block">
        <span className="block text-sm font-semibold text-ink"><EntityHoverCard type="company" id="company">{name}</EntityHoverCard></span>
        {profile.legal_name && profile.legal_name !== name && <span className="block text-ink-2">{profile.legal_name}</span>}
      </span>
      {(a.street || a.house_number || a.postal_code || a.city) && <span className="block">
        {(a.street || a.house_number) && <span className="block">{[a.street, a.house_number].filter(Boolean).join(' ')}</span>}
        {(a.postal_code || a.city) && <span className="block">{[a.postal_code, a.city].filter(Boolean).join(' ')}</span>}
      </span>}
      {contact.length > 0 && <span className="block">{contact.map(c => <span key={c} className="block">{c}</span>)}</span>}
      {ids.some(([, v]) => v) && <span className="block">{ids.filter(([, v]) => v).map(([k, v]) => <span key={k} className="block">{k} {v}</span>)}</span>}
    </address>
  )
}

// A finished address on the sheet: the name in bold, then its lines; Change
// (when offered) goes back to picking. customerId shows the customer's
// hover card on the name.
export function AddressBlock({ name, lines, onChange, customerId, children }: {
  name: string
  customerId?: string | null
  lines: string[]
  onChange?: () => void
  children?: ReactNode
}) {
  const { t } = useTranslation('documents')
  return (
    <div className="group/address space-y-1">
      <address className="not-italic text-sm leading-relaxed text-ink-2">
        <span className="block font-semibold text-ink"><EntityHoverCard type="customer" id={customerId}>{name}</EntityHoverCard></span>
        {lines.filter(Boolean).map((l, i) => <span key={i} className="block">{l}</span>)}
      </address>
      <div className="flex flex-wrap gap-3 text-2xs">
        {onChange && <button type="button" onClick={onChange} className="text-accent hover:underline">{t('contact.change')}</button>}
        {children}
      </div>
    </div>
  )
}

export interface RateTotal { rate_basis_points: number; net_minor: number; vat_minor: number }

// The summary under the lines: subtotal, VAT per rate, the total, extra
// rows (shipping, a fee) and the switch for whether prices include VAT.
export function SummaryBlock({ currency, net, byRate, gross, inclusive, onInclusive, extra, testIds = {} }: {
  currency: string
  net: number
  byRate: RateTotal[]
  gross: number
  inclusive: boolean
  onInclusive?: (on: boolean) => void
  extra?: ReactNode
  testIds?: { net?: string; vat?: string; total?: string }
}) {
  const { t, i18n } = useTranslation('documents')
  return (
    <div className="space-y-2">
      <SheetTotals>
        {extra}
        <TotalRow label={t('summary.subtotal')} testId={testIds.net}><Money minor={net} currency={currency} /></TotalRow>
        {byRate.map(r => (
          <TotalRow key={r.rate_basis_points} label={t('summary.vat', { rate: formatRate(r.rate_basis_points, i18n.language) })}
            testId={byRate.length === 1 ? testIds.vat : undefined}>
            <Money minor={r.vat_minor} currency={currency} />
          </TotalRow>
        ))}
        <TotalRow label={t('summary.total')} grand testId={testIds.total}><Money minor={gross} currency={currency} /></TotalRow>
      </SheetTotals>
      {onInclusive && (
        <label className="flex items-center justify-end gap-2 text-xs text-ink-3">
          <input type="checkbox" checked={inclusive} onChange={e => onInclusive(e.target.checked)} />
          {t('summary.pricesIncludeVat')}
        </label>
      )}
    </div>
  )
}
