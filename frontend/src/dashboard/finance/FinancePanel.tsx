import type { ElementType, ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { AlertTriangle, BookOpen, FileInput, Landmark, Receipt } from 'lucide-react'
import clsx from 'clsx'
import { Money } from '../../format/amountVisibility'
import { useDateFormat } from '../../format/DateFormatProvider'
import { EntityLink } from '../../entities/EntityLink'
import { BANK_PATH } from '../../bank/bankPaths'
import type { FinancialOverview, OverviewAttention, OverviewOpen, OverviewSection } from './types'

// The money part of the Today page: cash, what customers owe and what is
// owed to suppliers, the VAT to file and the result so far this year.
// Each card waits on its own skeleton, and a figure the server could not
// work out says so without hiding the others.

type T = (key: string, opts?: Record<string, unknown>) => string

export const financePaths = {
  chart: '/settings/chart',
  debtors: '/bookkeeping/reports/debtors',
  creditors: '/bookkeeping/reports/creditors',
  profit: '/bookkeeping/reports/profit',
  vat: (periodId: string) => `/bookkeeping/vat/${encodeURIComponent(periodId)}`,
  oss: '/bookkeeping/vat/oss',
  bank: BANK_PATH,
  journal: '/bookkeeping/journal',
  incoming: '/incoming?show=draft',
  rulePaymentFailed: '/invoices?show=rule_payment_failed',
  assets: '/assets',
}

export interface FinanceAttentionItem {
  key: string
  text: string
  action: string
  icon: ElementType
  tone: 'warning' | 'danger'
  to: string
}

// What the books need, as rows for the Today page's "Needs attention".
export function financeAttentionItems(a: OverviewAttention | undefined, t: T): FinanceAttentionItem[] {
  if (!a) return []
  const items: FinanceAttentionItem[] = []
  if (a.posting_problems > 0) items.push({
    key: 'posting', text: t('finance.attention.posting', { count: a.posting_problems }), action: t('finance.attention.postingAction'),
    icon: AlertTriangle, tone: 'danger', to: financePaths.journal,
  })
  if (a.missing_roles.includes('stock')) items.push({
    key: 'stock-roles', text: t('finance.attention.stockRoles'), action: t('finance.attention.rolesAction'),
    icon: BookOpen, tone: 'danger', to: financePaths.chart,
  })
  if (a.missing_roles.includes('fixed_assets')) items.push({
    key: 'asset-roles', text: t('finance.attention.assetRoles'), action: t('finance.attention.rolesAction'),
    icon: BookOpen, tone: 'danger', to: financePaths.assets,
  })
  if (a.open_transactions > 0) items.push({
    key: 'bank', text: t('finance.attention.bank', { count: a.open_transactions }), action: t('finance.attention.bankAction'),
    icon: Landmark, tone: 'warning', to: financePaths.bank,
  })
  if (a.rule_payment_failed > 0) items.push({
    key: 'rule-payment', text: t('finance.attention.rulePayment', { count: a.rule_payment_failed }), action: t('finance.attention.rulePaymentAction'),
    icon: Receipt, tone: 'danger', to: financePaths.rulePaymentFailed,
  })
  if (a.draft_documents > 0) items.push({
    key: 'drafts', text: t('finance.attention.drafts', { count: a.draft_documents }), action: t('finance.attention.draftsAction'),
    icon: FileInput, tone: 'warning', to: financePaths.incoming,
  })
  return items
}

function Card({ title, id, children, className, link }: {
  title: string; id: string; children: ReactNode; className?: string; link?: { to: string; label: string }
}) {
  return (
    <section aria-labelledby={id} className={clsx('bg-raised rounded-xl p-4 border border-line flex flex-col', className)}>
      <h4 id={id} className="text-sm font-semibold text-ink">{title}</h4>
      <div className="mt-3 flex-1">{children}</div>
      {link && (
        <Link to={link.to} className="mt-3 self-start text-xs font-medium text-accent hover:underline">{link.label}</Link>
      )}
    </section>
  )
}

function Skeleton() {
  return (
    <div data-testid="finance-skeleton" aria-hidden className="space-y-2">
      <div className="h-8 w-36 rounded bg-hover motion-safe:animate-pulse" />
      <div className="h-3 w-48 rounded bg-hover motion-safe:animate-pulse" />
    </div>
  )
}

function Unavailable({ t }: { t: T }) {
  return <p className="text-xs text-ink-4">{t('finance.unavailable')}</p>
}

// body renders a card's content: the skeleton while loading, a note when
// the server could not work this part out, empty when there is nothing
// to show (no VAT period yet), else the figures.
function body<V>(data: FinancialOverview | null, section: OverviewSection, value: V | undefined, t: T, render: (v: V) => ReactNode,
  empty?: string): ReactNode {
  if (!data) return <Skeleton />
  if (data.unavailable.includes(section)) return <Unavailable t={t} />
  if (value === undefined) return empty ? <p className="text-xs text-ink-4">{empty}</p> : <Unavailable t={t} />
  return render(value)
}

function Big({ minor, currency, tone }: { minor: number; currency: string; tone?: 'danger' }) {
  return (
    <p className={clsx('font-data text-2xl font-semibold tabular-nums', tone === 'danger' ? 'text-danger' : 'text-ink')}>
      <Money minor={minor} currency={currency} />
    </p>
  )
}

function OpenFigures({ open, currency, t }: { open: OverviewOpen; currency: string; t: T }) {
  return (
    <>
      <Big minor={open.total_minor} currency={currency} />
      <p className="mt-1 text-xs text-ink-3">{t('finance.open.documents', { count: open.documents })}</p>
      {open.overdue > 0 ? (
        <p className="mt-1 text-xs font-medium text-danger">
          {t('finance.open.overdue', { count: open.overdue })}: <Money minor={open.overdue_minor} currency={currency} />
        </p>
      ) : (
        <p className="mt-1 text-xs text-ink-4">{t('finance.open.noneOverdue')}</p>
      )}
    </>
  )
}

export function FinancePanel({ data, error }: { data: FinancialOverview | null; error: string | null }) {
  const { t: translate } = useTranslation('dashboard')
  const t = translate as T
  const { formatDate } = useDateFormat()

  if (data && !data.ledger) {
    return (
      <section aria-labelledby="today-money" className="space-y-4">
        <h3 id="today-money" className="caps-label-widest text-2xs font-bold text-ink">{t('finance.title')}</h3>
        <div className="bg-raised rounded-xl p-4 border border-line">
          <p className="text-sm text-ink-2">{t('finance.noChart')}</p>
          <Link to={financePaths.chart} className="mt-2 inline-block text-xs font-medium text-accent hover:underline">{t('finance.noChartLink')}</Link>
        </div>
      </section>
    )
  }
  if (error && !data) {
    return (
      <section aria-labelledby="today-money" className="space-y-4">
        <h3 id="today-money" className="caps-label-widest text-2xs font-bold text-ink">{t('finance.title')}</h3>
        <p role="alert" className="text-sm text-danger">{error}</p>
      </section>
    )
  }

  const currency = data?.currency || 'EUR'
  const today = data?.today ?? ''

  return (
    <section aria-labelledby="today-money" className="space-y-4">
      <h3 id="today-money" className="caps-label-widest text-2xs font-bold text-ink">{t('finance.title')}</h3>
      <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4">
        <Card id="finance-cash" title={t('finance.cash.title')} className="lg:row-span-2" link={{ to: financePaths.bank, label: t('finance.cash.link') }}>
          {body(data, 'cash', data?.cash, t, cash => (
            <>
              <Big minor={cash.total_minor} currency={currency} tone={cash.total_minor < 0 ? 'danger' : undefined} />
              {cash.accounts.length === 0 ? (
                <p className="mt-2 text-xs text-ink-4">{t('finance.cash.none')}</p>
              ) : (
                <ul className="mt-3 divide-y divide-line">
                  {cash.accounts.map(a => (
                    <li key={a.ledger_account_id} className="flex items-baseline justify-between gap-3 py-2">
                      <div className="min-w-0">
                        {a.financial_account_id ? (
                          <span className="block truncate text-xs font-medium text-ink">
                            <EntityLink type="bank-account" id={a.financial_account_id} className="hover:underline">{a.name}</EntityLink>
                          </span>
                        ) : (
                          <span className="block truncate text-xs font-medium text-ink">{a.name}</span>
                        )}
                        <span className="block text-2xs text-ink-4">
                          {a.last_import_at ? t('finance.cash.lastImport', { date: formatDate(a.last_import_at) }) : t('finance.cash.noImport')}
                        </span>
                      </div>
                      <Money minor={a.balance_minor} currency={currency} className="shrink-0 text-xs font-medium text-ink tabular-nums" />
                    </li>
                  ))}
                </ul>
              )}
            </>
          ))}
        </Card>

        <Card id="finance-receivables" title={t('finance.receivables.title')} link={{ to: financePaths.debtors, label: t('finance.receivables.link') }}>
          {body(data, 'receivables', data?.receivables, t, open => <OpenFigures open={open} currency={currency} t={t} />)}
        </Card>

        <Card id="finance-payables" title={t('finance.payables.title')} link={{ to: financePaths.creditors, label: t('finance.payables.link') }}>
          {body(data, 'payables', data?.payables, t, open => <OpenFigures open={open} currency={currency} t={t} />)}
        </Card>

        <Card id="finance-vat" title={t('finance.vat.title')}
          link={data?.vat ? { to: financePaths.vat(data.vat.period_id), label: t('finance.vat.link') } : undefined}>
          {body(data, 'vat', data?.vat, t, vat => {
            const late = vat.status === 'due' && today > vat.deadline
            return (
              <>
                <p className="text-xs text-ink-3">
                  {t(`finance.vat.status.${vat.status}`, { from: formatDate(vat.start), to: formatDate(vat.end) })}
                </p>
                <Big minor={Math.abs(vat.payable_minor)} currency={currency} />
                <p className="text-xs text-ink-3">{vat.payable_minor < 0 ? t('finance.vat.refund') : t('finance.vat.toPay')}</p>
                {vat.status !== 'filed' && (
                  <p className={clsx('mt-1 text-xs', late ? 'font-medium text-danger' : 'text-ink-3')}>
                    {t(late ? 'finance.vat.late' : 'finance.vat.deadline', { date: formatDate(vat.deadline) })}
                  </p>
                )}
                {data?.oss && (
                  <p className="mt-3 border-t border-line pt-2 text-xs text-ink-3">
                    <Link to={financePaths.oss} className="font-medium text-ink hover:underline">
                      {t(data.oss.over ? 'finance.oss.due' : 'finance.oss.running', { from: formatDate(data.oss.start), to: formatDate(data.oss.end) })}
                    </Link>
                    {': '}<Money minor={data.oss.vat_minor} currency={currency} />
                    {' · '}{t('finance.vat.deadline', { date: formatDate(data.oss.deadline) })}
                  </p>
                )}
              </>
            )
          }, t('finance.vat.none'))}
        </Card>

        <Card id="finance-profit" title={t('finance.profit.title')} link={{ to: financePaths.profit, label: t('finance.profit.link') }}>
          {body(data, 'profit', data?.profit, t, p => (
            <>
              <Big minor={p.result_minor} currency={currency} tone={p.result_minor < 0 ? 'danger' : undefined} />
              <p className="text-xs text-ink-3">{t('finance.profit.range', { from: formatDate(p.from), to: formatDate(p.to) })}</p>
              <dl className="mt-3 grid grid-cols-[1fr_auto] gap-x-3 gap-y-1 text-xs">
                <dt className="text-ink-3">{t('finance.profit.revenue')}</dt>
                <dd className="text-right tabular-nums text-ink"><Money minor={p.revenue_minor} currency={currency} /></dd>
                <dt className="text-ink-4">{t('finance.profit.lastYearResult')}</dt>
                <dd className="text-right tabular-nums text-ink-3"><Money minor={p.compare_result_minor} currency={currency} /></dd>
                <dt className="text-ink-4">{t('finance.profit.lastYearRevenue')}</dt>
                <dd className="text-right tabular-nums text-ink-3"><Money minor={p.compare_revenue_minor} currency={currency} /></dd>
              </dl>
            </>
          ))}
        </Card>
      </div>
    </section>
  )
}
