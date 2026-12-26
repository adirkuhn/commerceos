import { describe, it, expect } from 'vitest'
import { PAGE_ROUTES } from '../../../routes'
import i18next from 'i18next'
import type { ModuleId } from '../../../modules/modules'
import { navGroupsForRole, navTitle, roleLabel, HOME_LINK, sidebarActiveId, REPORT_SECTIONS } from '../navConfig'

const allOn = () => true

function ids(role?: string, isOn: (id: ModuleId) => boolean = allOn) {
  return navGroupsForRole(role, isOn).flatMap(g => g.items.map(i => i.id))
}

describe('navTitle', () => {
  it('gives every routed page a human title, never its internal id', () => {
    for (const { nav } of PAGE_ROUTES) {
      expect(navTitle(nav), nav).not.toBe(nav)
      expect(navTitle(nav), nav).not.toMatch(/^[a-z-]+$/)
    }
  })

  it('qualifies report pages with the Reports group', () => {
    expect(navTitle('reports-overview')).toBe('Reports: Overview')
    expect(navTitle('reports-sales-trends')).toBe('Reports: Sales Trends')
  })

  it('uses the sidebar label for regular pages', () => {
    expect(navTitle('sales-orders')).toBe('Sales Orders')
    expect(navTitle('dashboard')).toBe(HOME_LINK.label)
  })

  it('calls the home page Today', () => {
    expect(HOME_LINK.label).toBe('Today')
    expect(navTitle('dashboard')).toBe('Today')
  })
})

describe('navGroupsForRole', () => {
  it('lists each page once', () => {
    const all = ids('super_admin')
    expect(new Set(all).size).toBe(all.length)
  })

  it('shows team management only to owners and super admins', () => {
    expect(ids('customer_user')).not.toContain('users')
    expect(ids('customer_owner')).toContain('users')
    expect(ids('super_admin')).toContain('users')
  })

  it('shows platform operations only to super admins', () => {
    expect(ids('customer_owner')).not.toContain('scheduled-jobs')
    expect(ids('super_admin')).toContain('scheduled-jobs')
  })

  it('shows the assistant only to admin roles', () => {
    expect(ids('customer_user')).not.toContain('assistant')
    for (const role of ['customer_owner', 'customer_admin', 'super_admin']) {
      expect(ids(role), role).toContain('assistant')
    }
    expect(navTitle('assistant')).toBe('Assistant')
  })

  it('reaches every routed page from the sidebar or the reports list', () => {
    const reachable = new Set([HOME_LINK.id, ...ids('super_admin'), ...REPORT_SECTIONS.flatMap(s => s.items.map(i => i.id))])
    const unlisted = ['orders', 'shipping', 'search']
    for (const { nav } of PAGE_ROUTES) {
      if (unlisted.includes(nav)) continue
      expect(reachable.has(nav), nav).toBe(true)
    }
  })

  it('keeps the sidebar short: one reports link for every report', () => {
    expect(ids('super_admin').filter(id => id.startsWith('reports-'))).toEqual(['reports-overview'])
  })

  it('puts setup pages in their own group, collapsed until needed', () => {
    const setup = navGroupsForRole('super_admin').find(g => g.id === 'setup')
    expect(setup?.collapsedByDefault).toBe(true)
    expect(setup?.pinned).toBe(true)
    expect(setup?.items.map(i => i.id)).toEqual(
      expect.arrayContaining(['integrations', 'webhooks', 'sync-log', 'users', 'scheduled-jobs', 'settings']),
    )
  })

  it('orders the work groups contacts, sales, warehouse, catalog, buying, financial, marketing', () => {
    const order = navGroupsForRole('customer_owner', allOn).map(g => g.id)
    expect(order).toEqual(['assistant', 'contacts', 'sales', 'warehouse', 'shipping', 'catalog', 'buying', 'financial', 'marketing', 'insight', 'setup'])
    const sales = navGroupsForRole('customer_owner', allOn).find(g => g.id === 'sales')
    expect(sales?.items.map(i => i.id)).toEqual(['quotes', 'sales-orders', 'refunds-to-pay', 'invoices', 'sales-channels'])
  })

  it('shows Financial > Incoming only with the Financial module', () => {
    const groups = (isOn: (id: string) => boolean) => navGroupsForRole('customer_owner', isOn as never).map(g => g.id)
    expect(groups(id => id !== 'financial')).not.toContain('financial')
    expect(navGroupsForRole('customer_owner', allOn).find(g => g.id === 'financial')?.items.map(i => i.id)).toEqual(['incoming', 'bank', 'bookkeeping', 'assets'])
  })

  it('shows Invoices only with the Invoices module', () => {
    const items = (isOn: (id: string) => boolean) =>
      navGroupsForRole('customer_owner', isOn as never).find(g => g.id === 'sales')?.items.map(i => i.id)
    expect(items(id => id !== 'invoices')).not.toContain('invoices')
    expect(items(() => true)).toContain('invoices')
  })

  it('leaves out the pages of modules that are off, and groups left empty', () => {
    const off = new Set<ModuleId>(['marketing', 'reports', 'channels'])
    const shown = ids('customer_owner', id => !off.has(id))
    expect(shown).not.toContain('promotions')
    expect(shown).not.toContain('reports-overview')
    expect(shown).not.toContain('sales-channels')
    expect(shown).not.toContain('sync-log')
    expect(shown).toContain('quotes')
    expect(navGroupsForRole('customer_owner', id => !off.has(id)).map(g => g.id)).not.toContain('marketing')
  })

  it('hides the AI assistant until the shop turns it on', () => {
    expect(ids('customer_owner', id => id !== 'assistant')).not.toContain('assistant')
    expect(navGroupsForRole('customer_owner').map(g => g.id)).not.toContain('assistant')
  })

  it('keeps group labels following the language', async () => {
    const sales = navGroupsForRole('customer_owner', allOn).find(g => g.id === 'sales')!
    expect(sales.label).toBe('Sales')
    await i18next.changeLanguage('nl')
    expect(sales.label).toBe('Verkoop')
    await i18next.changeLanguage('en')
  })

  it('groups daily warehouse work together', () => {
    const warehouse = navGroupsForRole('customer_user').find(g => g.id === 'warehouse')
    expect(warehouse?.items.map(i => i.id)).toEqual(['picking', 'packing', 'stock-issues', 'inventory', 'warehouses'])
  })

  it('puts handing packages to carriers with shipping, not with warehouse work', () => {
    const groups = navGroupsForRole('customer_owner', () => true)
    expect(groups.find(g => g.id === 'shipping')?.items.map(i => i.id)).toContain('handover')
    expect(groups.find(g => g.id === 'warehouse')?.items.map(i => i.id)).not.toContain('handover')
  })

  it('highlights the one reports link on every report page', () => {
    expect(sidebarActiveId('reports-customer-rfm')).toBe('reports-overview')
    expect(sidebarActiveId('products')).toBe('products')
  })

  it('names list pages with plural nouns', () => {
    const labels = navGroupsForRole('super_admin').flatMap(g => g.items.map(i => i.label))
    expect(labels).toContain('Sales Orders')
    expect(labels).toContain('Customers')
    expect(labels).not.toContain('Sales Order')
    expect(labels).not.toContain('Customer')
  })
})

describe('roleLabel', () => {
  it('turns lm2 role claims into words people use', () => {
    expect(roleLabel('customer_owner')).toBe('Owner')
    expect(roleLabel('customer_admin')).toBe('Admin')
    expect(roleLabel('customer_user')).toBe('User')
    expect(roleLabel('super_admin')).toBe('Platform admin')
  })

  it('falls back to a generic label for unknown roles', () => {
    expect(roleLabel(undefined)).toBe('Signed in')
    expect(roleLabel('something_new')).toBe('Signed in')
  })
})

describe('REPORT_SECTIONS', () => {
  it('lists every report exactly once', () => {
    const reportIds = PAGE_ROUTES.map(r => r.nav).filter(id => id.startsWith('reports-'))
    const listed = REPORT_SECTIONS.flatMap(s => s.items.map(i => i.id))
    expect([...listed].sort()).toEqual([...reportIds].sort())
  })
})
