import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { Money } from '../format/amountVisibility'
import { CopyAmount } from './CopyAmount'
import type { IncomeTax, TaxBalanceLine, TaxResultLine } from './types'

const TH = 'px-3 py-2 font-medium text-ink-4 caps-label text-left'
const accountPath = (id: string) => `/bookkeeping/accounts/${encodeURIComponent(id)}`

// The accounts in a line, folded away: to check what a figure holds.
function Accounts({ accounts, amount }: {
  accounts: { account_id: string; code: string; name: string; by_type: boolean }[]
  amount: (i: number) => React.ReactNode
}) {
  const { t } = useTranslation('owners')
  return (
    <details className="mt-0.5">
      <summary className="cursor-pointer text-2xs text-ink-4">{t('incomeTax.accounts', { count: accounts.length })}</summary>
      <ul className="mt-1 space-y-0.5">
        {accounts.map((a, i) => (
          <li key={a.account_id} className="flex gap-2 text-2xs text-ink-3">
            <Link to={accountPath(a.account_id)} className="hover:underline">{a.code} {a.name}</Link>
            {a.by_type && <span className="text-warning">{t('incomeTax.byType')}</span>}
            <span className="ml-auto tabular-nums">{amount(i)}</span>
          </li>
        ))}
      </ul>
    </details>
  )
}

function BalanceRows({ lines, currency }: { lines: TaxBalanceLine[]; currency: string }) {
  const { t } = useTranslation('owners')
  return (
    <>
      {lines.map(l => (
        <tr key={l.key} className="border-b border-line/60 align-top">
          <td className="px-3 py-2">
            {t(`incomeTax.lines.${l.key}`)}
            <Accounts accounts={l.accounts} amount={i => <><Money minor={l.accounts[i].start_minor} currency={currency} /> → <Money minor={l.accounts[i].end_minor} currency={currency} /></>} />
          </td>
          <td className="px-3 py-2 text-right"><CopyAmount minor={l.start_minor} currency={currency} label={t(`incomeTax.lines.${l.key}`)} /></td>
          <td className="px-3 py-2 text-right"><CopyAmount minor={l.end_minor} currency={currency} label={t(`incomeTax.lines.${l.key}`)} /></td>
        </tr>
      ))}
    </>
  )
}

function ResultRows({ lines, currency }: { lines: TaxResultLine[]; currency: string }) {
  const { t } = useTranslation('owners')
  return (
    <>
      {lines.map(l => (
        <tr key={l.key} className="border-b border-line/60 align-top">
          <td className="px-3 py-2">
            {t(`incomeTax.lines.${l.key}`)}
            <Accounts accounts={l.accounts} amount={i => <Money minor={l.accounts[i].minor} currency={currency} />} />
          </td>
          <td className="px-3 py-2 text-right"><CopyAmount minor={l.minor} currency={currency} label={t(`incomeTax.lines.${l.key}`)} /></td>
        </tr>
      ))}
    </>
  )
}

// CompanyFigures: the business's balance sheet and profit and loss in the
// return's lines.
export function CompanyFigures({ tax, currency }: { tax: IncomeTax; currency: string }) {
  const { t } = useTranslation('owners')
  const b = tax.balance
  const total = (label: string, start: number, end: number) => (
    <tr className="font-semibold">
      <td className="px-3 py-2">{label}</td>
      <td className="px-3 py-2 text-right tabular-nums"><Money minor={start} currency={currency} /></td>
      <td className="px-3 py-2 text-right tabular-nums"><Money minor={end} currency={currency} /></td>
    </tr>
  )
  return (
    <div className="grid gap-6 xl:grid-cols-2 items-start">
      <section aria-labelledby="tax-balance" className="rounded-xl border border-line bg-raised overflow-hidden">
        <h2 id="tax-balance" className="px-3 py-2.5 text-xs font-semibold text-ink border-b border-line">{t('incomeTax.balance')}</h2>
        <table className="w-full text-xs">
          <thead className="border-b border-line bg-sunken">
            <tr><th className={TH}>{t('incomeTax.line')}</th><th className={`${TH} text-right`}>{t('incomeTax.start')}</th><th className={`${TH} text-right`}>{t('incomeTax.end')}</th></tr>
          </thead>
          <tbody>
            <tr><td colSpan={3} className="px-3 pt-3 pb-1 text-2xs font-semibold text-ink-4 caps-label">{t('incomeTax.assets')}</td></tr>
            <BalanceRows lines={b.assets} currency={currency} />
            {total(t('incomeTax.totalAssets'), b.assets_start_minor, b.assets_end_minor)}
            <tr><td colSpan={3} className="px-3 pt-3 pb-1 text-2xs font-semibold text-ink-4 caps-label">{t('incomeTax.liabilities')}</td></tr>
            <BalanceRows lines={b.liabilities} currency={currency} />
            {total(t('incomeTax.totalLiabilities'), b.liabilities_start_minor, b.liabilities_end_minor)}
          </tbody>
        </table>
        {(b.unclosed_result_start_minor !== 0 || b.unclosed_result_end_minor !== 0) && (
          <p className="px-3 py-2 text-2xs text-ink-4 border-t border-line">{t('incomeTax.unclosed')}</p>
        )}
      </section>
      <section aria-labelledby="tax-results" className="rounded-xl border border-line bg-raised overflow-hidden">
        <h2 id="tax-results" className="px-3 py-2.5 text-xs font-semibold text-ink border-b border-line">{t('incomeTax.results')}</h2>
        <table className="w-full text-xs">
          <tbody>
            <tr><td colSpan={2} className="px-3 pt-3 pb-1 text-2xs font-semibold text-ink-4 caps-label">{t('incomeTax.income')}</td></tr>
            <ResultRows lines={tax.results.income} currency={currency} />
            <tr><td colSpan={2} className="px-3 pt-3 pb-1 text-2xs font-semibold text-ink-4 caps-label">{t('incomeTax.costs')}</td></tr>
            <ResultRows lines={tax.results.costs} currency={currency} />
            <tr className="font-semibold">
              <td className="px-3 py-2">{t('incomeTax.result')}</td>
              <td className="px-3 py-2 text-right"><CopyAmount minor={tax.results.result_minor} currency={currency} label={t('incomeTax.result')} /></td>
            </tr>
          </tbody>
        </table>
      </section>
    </div>
  )
}
