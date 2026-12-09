import type { Page, Route } from '@playwright/test'
import { test, expect, api, mintToken, API_BASE_URL } from './fixtures'

// The first-run set-up checklist on Today and in Settings. The screens run
// against a stand-in (the local shop is already set up, and keeping its
// modules would write choices that cannot be taken back); the real backend
// is then asked, putting back what it changes, that hiding and showing the
// checklist works for owners and is refused to staff.
type Checklist = {
  items: { step: string; status: string; missing: string[] }[]
  done: number; total: number; complete: boolean; dismissed_at: string | null
}

const API_ORIGIN = new URL(API_BASE_URL).origin

const json = (route: Route, status: number, body: unknown) => route.fulfill({
  status, headers: { 'content-type': 'application/json', 'access-control-allow-origin': '*' }, body: JSON.stringify(body),
})

function checklist(over: Partial<Checklist> = {}): Checklist {
  return {
    items: [
      { step: 'company', status: 'todo', missing: ['address'] },
      { step: 'timezone', status: 'done', missing: [] },
      { step: 'modules', status: 'todo', missing: [] },
      { step: 'email', status: 'todo', missing: [] },
      { step: 'layout', status: 'done', missing: ['logo'] },
    ],
    done: 2, total: 5, complete: false, dismissed_at: null,
    ...over,
  }
}

// The stand-in keeps its own state, so a change shows on the next load.
async function standIn(page: Page) {
  let state = checklist()
  const calls: string[] = []
  await page.route(url => url.origin === API_ORIGIN && url.pathname.includes('/setup-checklist'), async route => {
    const req = route.request()
    const path = new URL(req.url()).pathname
    if (req.method() === 'OPTIONS') return route.fulfill({ status: 204, headers: {
      'access-control-allow-origin': '*', 'access-control-allow-methods': 'GET,PUT,POST,DELETE', 'access-control-allow-headers': '*' } })
    calls.push(`${req.method()} ${path.replace(/^.*\/setup-checklist/, '/setup-checklist')}`)
    if (path.endsWith('/modules-kept')) {
      state = { ...state, done: state.done + 1, items: state.items.map(i => (i.step === 'modules' ? { ...i, status: 'done' } : i)) }
    } else if (path.endsWith('/dismissal')) {
      state = { ...state, dismissed_at: req.method() === 'PUT' ? '2026-12-05T09:00:00Z' : null }
    }
    return json(route, 200, { data: state, error: null })
  })
  return calls
}

test.describe('set-up checklist', () => {
  test('on Today: steps, progress, keeping the modules and hiding it', async ({ page }) => {
    const calls = await standIn(page)
    await page.goto('/')

    const panel = page.getByRole('region', { name: 'Set up your shop' })
    await expect(panel).toBeVisible()
    await expect(panel.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '2')
    await expect(panel.getByText('Address incomplete')).toBeVisible()
    await expect(panel.locator('li[data-step="company"]').getByRole('link', { name: 'Set up' })).toHaveAttribute('href', '/settings/company')
    await expect(panel.locator('li[data-step="layout"]').getByText('No logo yet')).toBeVisible()

    await panel.getByRole('button', { name: 'Keep as they are' }).click()
    await expect(panel.locator('li[data-step="modules"]')).toHaveAttribute('data-status', 'done')
    await expect(panel.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '3')

    await panel.getByRole('button', { name: 'Hide' }).click()
    await expect(panel).toBeHidden()
    expect(calls).toContain('POST /setup-checklist/modules-kept')
    expect(calls).toContain('PUT /setup-checklist/dismissal')

    // Hidden from Today, still in Settings, from where it comes back.
    await page.goto('/settings/setup')
    const section = page.getByRole('region', { name: 'Set up your shop' })
    await section.getByRole('button', { name: 'Show on Today again' }).click()
    await expect(section.getByRole('button', { name: 'Show on Today again' })).toBeHidden()
    await page.goto('/')
    await expect(page.getByRole('region', { name: 'Set up your shop' })).toBeVisible()
    expect(calls).toContain('DELETE /setup-checklist/dismissal')
  })

  test('the real API reads the shop, hides and shows for owners, refuses staff, and puts it back', async ({ request }) => {
    const token = mintToken()
    const before = await api<Checklist>(request, token, '/setup-checklist', { method: 'GET' })
    expect(before.total).toBeGreaterThanOrEqual(5)
    expect(before.items.map(i => i.step).slice(0, 4)).toEqual(['company', 'timezone', 'modules', 'email'])
    expect(before.done).toBe(before.items.filter(i => i.status === 'done').length)
    try {
      const hidden = await api<Checklist>(request, token, '/setup-checklist/dismissal', { method: 'PUT' })
      expect(hidden.dismissed_at).not.toBeNull()
      const shown = await api<Checklist>(request, token, '/setup-checklist/dismissal', { method: 'DELETE' })
      expect(shown.dismissed_at).toBeNull()
      expect(shown.done).toBe(before.done)

      const staff = await request.fetch(`${API_BASE_URL}/setup-checklist`, { headers: { Authorization: `Bearer ${mintToken('customer_user')}` } })
      expect(staff.status()).toBe(403)
      expect(await staff.text()).toContain('SETUP_CHECKLIST_ADMIN_ONLY')
    } finally {
      // Put the shop's choice back as it was.
      const now = await api<Checklist>(request, mintToken(), '/setup-checklist', { method: 'GET' })
      if (before.dismissed_at && !now.dismissed_at) await api(request, mintToken(), '/setup-checklist/dismissal', { method: 'PUT' })
      if (!before.dismissed_at && now.dismissed_at) await api(request, mintToken(), '/setup-checklist/dismissal', { method: 'DELETE' })
    }
  })
})
