import { Link, useLocation, useNavigate } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { idFromPath } from '../routes'
import { AccountPage } from '../journal/AccountPage'
import type { BooksTab } from '../journal/BooksHeader'
import { EntryPage } from '../journal/EntryPage'
import { JournalList } from '../journal/JournalList'
import { OpeningBalanceView } from '../journal/OpeningBalanceView'
import { PeriodsView } from '../journal/PeriodsView'
import { TrialBalanceView } from '../journal/TrialBalanceView'
import { today, yearOf } from '../journal/lines'
import { useBooks } from '../journal/useBooks'
import { ReportsView } from '../journal/reports/ReportsView'
import { VatView } from '../journal/vat/VatView'

const TAB_PATH: Record<BooksTab, string> = {
  journal: '/bookkeeping',
  trialBalance: '/bookkeeping/trial-balance',
  opening: '/bookkeeping/opening-balance',
  periods: '/bookkeeping/periods',
  vat: '/bookkeeping/vat',
  reports: '/bookkeeping/reports',
}

// Bookkeeping: the journal at /bookkeeping, one entry at
// /bookkeeping/entries/<id>, the trial balance at
// /bookkeeping/trial-balance, one account's lines at
// /bookkeeping/accounts/<id> (?from=&to=), and the opening balance at
// /bookkeeping/opening-balance, and the financial years and VAT periods
// at /bookkeeping/periods, and the VAT returns, EU sales listing and OSS
// at /bookkeeping/vat (one period's at /bookkeeping/vat/<id>, OSS at
// /bookkeeping/vat/oss), and the reports at /bookkeeping/reports (the
// balance sheet; /bookkeeping/reports/<profit|debtors|creditors|auditfile>
// for the others). Owners and admins post and close years; only
// the owner reopens one; everyone reads.
export default function Bookkeeping() {
  const { t } = useTranslation('journal')
  const { token, user } = useAuth()
  const location = useLocation()
  const navigate = useNavigate()
  const books = useBooks(token ?? '')
  const canPost = user?.role !== 'customer_user'
  const isOwner = user?.role === 'customer_owner' || user?.role === 'super_admin'
  const sub = idFromPath(location.pathname, '/bookkeeping') ?? ''
  const onTab = (tab: BooksTab) => navigate(TAB_PATH[tab])
  const openEntry = (id: string) => navigate(`/bookkeeping/entries/${encodeURIComponent(id)}`)
  const openAccount = (id: string, period?: { from: string; to: string }) =>
    navigate(`/bookkeeping/accounts/${encodeURIComponent(id)}${period ? `?${new URLSearchParams(period)}` : ''}`)

  if (books.accounts === null) return null
  if (books.accounts.length === 0) {
    return (
      <div className="p-5 max-w-xl space-y-3">
        <h1 className="text-sm font-semibold text-ink">{t('title')}</h1>
        {books.error && <p role="alert" className="text-xs text-danger">{books.error}</p>}
        <p className="text-xs text-ink-3">{t('noChart')}</p>
        <Link to="/settings/chart" className="inline-block text-xs text-accent hover:underline">{t('noChartLink')}</Link>
      </div>
    )
  }

  const shared = { token: token ?? '', accounts: books.accounts, currency: books.currency }
  if (sub.startsWith('entries/')) {
    const id = sub.slice('entries/'.length)
    return <EntryPage key={id} {...shared} id={id} canPost={canPost} onBack={() => navigate('/bookkeeping')} onOpen={openEntry} onAccount={id => openAccount(id)} />
  }
  if (sub.startsWith('accounts/')) {
    const id = sub.slice('accounts/'.length)
    const q = new URLSearchParams(location.search)
    const year = yearOf(today())
    return <AccountPage key={id} {...shared} id={id} initial={{ from: q.get('from') ?? year.from, to: q.get('to') ?? year.to }}
      onBack={() => navigate(TAB_PATH.trialBalance)} onEntry={openEntry} />
  }
  if (sub === 'trial-balance') return <TrialBalanceView token={shared.token} currency={shared.currency} onTab={onTab} onAccount={openAccount} />
  if (sub === 'opening-balance') return <OpeningBalanceView {...shared} canPost={canPost} onTab={onTab} />
  if (sub === 'vat' || sub.startsWith('vat/')) {
    return <VatView token={shared.token} canPost={canPost} isOwner={isOwner} path={sub === 'vat' ? '' : sub.slice('vat/'.length)} onTab={onTab} navigate={navigate} />
  }
  if (sub === 'reports' || sub.startsWith('reports/')) {
    return <ReportsView token={shared.token} currency={shared.currency} path={sub === 'reports' ? '' : sub.slice('reports/'.length)} onTab={onTab}
      onAccount={id => openAccount(id)} navigate={navigate} />
  }
  if (sub === 'periods') return <PeriodsView token={shared.token} currency={shared.currency} canPost={canPost} isOwner={isOwner} onTab={onTab} />
  return <JournalList {...shared} canPost={canPost} onTab={onTab} onOpen={openEntry} />
}
