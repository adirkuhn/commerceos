// The bookkeeping pages and how the side navigation groups them: VAT
// first (what a shop owner files), then the reports, then the views an
// accountant works in. Each page has one path under /bookkeeping; the
// deep paths (a VAT return, an entry, an account) belong to the page
// they were opened from.

import { carryPeriod } from './reports/reportFilter'

export type BooksPage =
  | 'vatReturns' | 'oss'
  | 'balance' | 'profit' | 'debtors' | 'creditors' | 'stock' | 'auditfile'
  | 'partners' | 'incomeTax'
  | 'journal' | 'trialBalance' | 'opening' | 'periods'

export type BooksGroupId = 'vat' | 'reports' | 'owners' | 'advanced'

export interface BooksGroup {
  id: BooksGroupId
  pages: BooksPage[]
}

export const BOOKS_GROUPS: BooksGroup[] = [
  { id: 'vat', pages: ['vatReturns', 'oss'] },
  { id: 'reports', pages: ['balance', 'profit', 'debtors', 'creditors', 'stock', 'auditfile'] },
  // Who owns the business: partners and how each year's profit is theirs.
  { id: 'owners', pages: ['partners', 'incomeTax'] },
  { id: 'advanced', pages: ['journal', 'trialBalance', 'opening', 'periods'] },
]

const PATHS: Record<BooksPage, string> = {
  vatReturns: '/bookkeeping',
  oss: '/bookkeeping/vat/oss',
  balance: '/bookkeeping/reports',
  profit: '/bookkeeping/reports/profit',
  debtors: '/bookkeeping/reports/debtors',
  creditors: '/bookkeeping/reports/creditors',
  stock: '/bookkeeping/reports/stock',
  auditfile: '/bookkeeping/reports/auditfile',
  partners: '/bookkeeping/partners',
  incomeTax: '/bookkeeping/income-tax',
  journal: '/bookkeeping/journal',
  trialBalance: '/bookkeeping/trial-balance',
  opening: '/bookkeeping/opening-balance',
  periods: '/bookkeeping/periods',
}

const REPORTS: BooksPage[] = ['profit', 'debtors', 'creditors', 'stock', 'auditfile']

export function booksPath(page: BooksPage): string {
  return PATHS[page]
}

// booksLink is where the navigation goes from one page to another: going
// from report to report keeps the period picked (its query keys).
export function booksLink(to: BooksPage, from: BooksPage, search: string): string {
  if (groupOf(to) !== 'reports' || groupOf(from) !== 'reports') return PATHS[to]
  return PATHS[to] + carryPeriod(search)
}

export function groupOf(page: BooksPage): BooksGroupId {
  return BOOKS_GROUPS.find(g => g.pages.includes(page))!.id
}

// pageOf is the page a path under /bookkeeping (without that prefix)
// belongs to; an unknown path is the VAT returns.
export function pageOf(sub: string): BooksPage {
  if (sub === 'vat/oss') return 'oss'
  if (sub === 'reports' || sub.startsWith('reports/')) {
    const r = sub.slice('reports/'.length) as BooksPage
    return REPORTS.includes(r) ? r : 'balance'
  }
  if (sub === 'journal' || sub.startsWith('entries/')) return 'journal'
  if (sub === 'trial-balance' || sub.startsWith('accounts/')) return 'trialBalance'
  if (sub === 'opening-balance') return 'opening'
  if (sub === 'periods') return 'periods'
  // A partner's page and a year's profit split belong to the partners.
  if (sub === 'income-tax' || sub.startsWith('income-tax/')) return 'incomeTax'
  if (sub === 'partners' || sub.startsWith('partners/') || sub.startsWith('profit-split/')) return 'partners'
  return 'vatReturns'
}
