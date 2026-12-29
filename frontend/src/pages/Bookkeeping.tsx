import type { ReactNode } from 'react'
import { Link, useLocation, useNavigate } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { idFromPath } from '../routes'
import { ChartHeldBanner } from '../bookkeeping/ChartHeldBanner'
import { AccountPage } from '../journal/AccountPage'
import { BooksNav } from '../journal/BooksNav'
import { booksLink, booksPath, pageOf } from '../journal/booksNav'
import { EntryPage } from '../journal/EntryPage'
import { JournalList } from '../journal/JournalList'
import { OpeningBalanceView } from '../journal/OpeningBalanceView'
import { PeriodsView } from '../journal/PeriodsView'
import { PartnersPage } from '../owners/PartnersPage'
import { PartnerPage } from '../owners/PartnerPage'
import { IncomeTaxPage } from '../owners/IncomeTaxPage'
import { TaxFiguresPage } from '../owners/TaxFiguresPage'
import { ProfitSplitPage } from '../owners/ProfitSplitPage'
import { TrialBalanceView } from '../journal/TrialBalanceView'
import { today, yearOf } from '../journal/lines'
import { useBooks } from '../journal/useBooks'
import { ReportsView } from '../journal/reports/ReportsView'
import { VatView } from '../journal/vat/VatView'
import { entityPath } from '../entities/entityTypes'

// Bookkeeping, with a side navigation in four groups:
//   VAT: the returns at /bookkeeping (one period's at /bookkeeping/vat/<id>,
//     a box's records at /bookkeeping/vat/<id>/boxes/<box>;
//     /bookkeeping/vat still opens the list) and OSS at /bookkeeping/vat/oss;
//   Reports: the balance sheet at /bookkeeping/reports, the others at
//     /bookkeeping/reports/<profit|debtors|creditors|stock|auditfile>;
//   Advanced: the journal at /bookkeeping/journal (an entry at
//     /bookkeeping/entries/<id>), the trial balance at
//     /bookkeeping/trial-balance (an account at /bookkeeping/accounts/<id>
//     ?from=&to=), the opening balance at /bookkeeping/opening-balance and
//     the years and VAT periods at /bookkeeping/periods;
//   Owners: the legal form and partners at /bookkeeping/partners (a
//     partner at /bookkeeping/partners/<id>, edited at .../edit), a year's
//     profit split at /bookkeeping/profit-split/<yearId>, and what each
//     partner copies into their income-tax return at
//     /bookkeeping/income-tax?year=&partner= (owners and admins only).
// Owners and admins post and close years; only the owner reopens one or
// marks returns filed elsewhere; everyone reads.
export default function Bookkeeping() {
  const { t } = useTranslation('journal')
  const { token, user } = useAuth()
  const location = useLocation()
  const navigate = useNavigate()
  const books = useBooks(token ?? '')
  const canPost = user?.role !== 'customer_user'
  const isOwner = user?.role === 'customer_owner' || user?.role === 'super_admin'
  const sub = idFromPath(location.pathname, '/bookkeeping') ?? ''
  const page = pageOf(sub)
  const openEntry = (id: string) => navigate(entityPath('journal-entry', id))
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
  const view = (): ReactNode => {
    if (sub.startsWith('entries/')) {
      const id = sub.slice('entries/'.length)
      return <EntryPage key={id} {...shared} id={id} canPost={canPost} onBack={() => navigate(booksPath('journal'))} onOpen={openEntry} onAccount={id => openAccount(id)} />
    }
    if (sub.startsWith('accounts/')) {
      const id = sub.slice('accounts/'.length)
      const q = new URLSearchParams(location.search)
      const year = yearOf(today())
      return <AccountPage key={id} {...shared} id={id} initial={{ from: q.get('from') ?? year.from, to: q.get('to') ?? year.to }}
        onBack={() => navigate(booksPath('trialBalance'))} onEntry={openEntry} />
    }
    if (sub === 'income-tax/figures') return <TaxFiguresPage token={shared.token} canPost={canPost} />
    if (sub.startsWith('profit-split/')) {
      const yearId = sub.slice('profit-split/'.length)
      return <ProfitSplitPage key={yearId} token={shared.token} yearId={yearId} currency={shared.currency} canPost={canPost} />
    }
    if (sub.startsWith('partners/')) {
      const [id, mode] = sub.slice('partners/'.length).split('/')
      return <PartnerPage key={id} token={shared.token} id={id} editing={mode === 'edit'} accounts={shared.accounts} canPost={canPost} onAccountsStale={books.reload} />
    }
    switch (page) {
      case 'partners': return <PartnersPage token={shared.token} canPost={canPost} />
      case 'incomeTax': return <IncomeTaxPage token={shared.token} currency={shared.currency} canPost={canPost} />
      case 'journal': return <JournalList {...shared} canPost={canPost} onOpen={openEntry} />
      case 'trialBalance': return <TrialBalanceView token={shared.token} currency={shared.currency} onAccount={openAccount} />
      case 'opening': return <OpeningBalanceView {...shared} canPost={canPost} />
      case 'periods': return <PeriodsView token={shared.token} currency={shared.currency} canPost={canPost} isOwner={isOwner} />
      case 'balance': case 'profit': case 'debtors': case 'creditors': case 'stock': case 'auditfile':
        return <ReportsView token={shared.token} currency={shared.currency} path={sub.startsWith('reports/') ? sub.slice('reports/'.length) : ''}
          onAccount={openAccount} navigate={navigate} />
      case 'vatReturns': case 'oss':
        return <VatView token={shared.token} canPost={canPost} isOwner={isOwner} path={sub.startsWith('vat/') ? sub.slice('vat/'.length) : ''} navigate={navigate} />
    }
  }

  return (
    <div className="flex flex-col md:flex-row h-full overflow-hidden">
      <BooksNav active={page} onSelect={p => navigate(booksLink(p, page, location.search))} />
      <div className="flex-1 min-w-0 min-h-0 flex flex-col overflow-hidden">
        <ChartHeldBanner className="mx-5 mt-4 shrink-0" />
        <div className="flex-1 min-h-0 overflow-hidden">{view()}</div>
      </div>
    </div>
  )
}
