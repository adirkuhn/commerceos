import { devices } from '@playwright/test'
import { test, expect } from './fixtures'

const LM2_HOST = new URL(process.env.VITE_LM2_LOGIN_URL ?? 'https://lm2.dev.localhost/app/app-login').host

// Screenshot tour for human review (no pixel assertions): the main screens
// in both appearances, plus the scanner at phone size. Images land in
// e2e-screenshots/. Each page must render without console errors.
const PAGES: [string, string][] = [
  ['dashboard', '/'],
  ['sales-orders', '/sales-orders'],
  ['customers', '/customers'],
  ['picking', '/picking'],
  ['packing', '/packing'],
  ['products', '/products'],
  ['inventory', '/inventory'],
  ['suppliers', '/suppliers'],
  ['reports-overview', '/reports'],
  ['reports-sales-trends', '/reports/sales-trends'],
  ['settings', '/settings'],
  ['procurement', '/procurement'],
  ['promotions', '/promotions'],
  ['coupons', '/coupons'],
  ['collections', '/collections'],
  ['reviews', '/reviews'],
  ['stock-issues', '/stock-issues'],
  ['unmatched-skus', '/unmatched-skus'],
  ['warehouses', '/warehouses'],
  ['webhooks', '/webhooks'],
  ['sync-log', '/sync-log'],
  ['users', '/users'],
  ['newsletter', '/newsletter'],
]

for (const look of ['wallet', 'graphite'] as const) for (const appearance of ['light', 'dark'] as const) {
  test.describe(`${look} look, ${appearance} appearance`, () => {
    test.use({ appearance, look })

    for (const [name, path] of PAGES) {
      test(`${name}`, async ({ page }) => {
        const errors: string[] = []
        page.on('pageerror', e => errors.push(e.message))
        // A failed load names its URL only in the message's location.
        page.on('console', m => { if (m.type() === 'error') errors.push(`${m.text()} ${m.location().url}`.trim()) })
        // lm2 (team members) doesn't allow the dev-server origin, and isn't
        // there at all on a CI runner -- an environment limit, not a page error.
        const pageErrors = () => errors.filter(e => !e.includes(LM2_HOST) && !e.includes('ERR_FAILED'))

        // Until the backend image with GET /dashboard/today is deployed the
        // live API 404s it -- show sample counts then so Today still renders.
        await page.route('**/dashboard/today', async route => {
          const live = await route.fetch()
          // This route replaces the fixture's, so it adds the CORS header too.
          const headers = { ...live.headers(), 'access-control-allow-origin': (await route.request().headerValue('origin')) ?? '*' }
          if (live.status() !== 404) return route.fulfill({ response: live, headers })
          return route.fulfill({
            response: live, status: 200, headers,
            json: { data: { to_pick: 14, to_pack: 6, stock_issues: 1, unmatched_skus: 2, expiring_batches: 4, expired_batches: 0 }, error: null },
          })
        })

        await page.setViewportSize({ width: 1440, height: 900 })
        await page.goto(path)
        await page.waitForLoadState('networkidle')
        await page.screenshot({ path: `e2e-screenshots/${look}-${appearance}-${name}.png` })
        expect(pageErrors(), pageErrors().join('\n')).toEqual([])
      })
    }

    test('search box', async ({ page }) => {
      await page.setViewportSize({ width: 1440, height: 900 })
      await page.goto('/')
      await page.keyboard.press('ControlOrMeta+k')
      await page.getByRole('combobox', { name: 'Search everything...' }).fill('pro')
      await page.waitForLoadState('networkidle')
      await page.screenshot({ path: `e2e-screenshots/${look}-${appearance}-search.png` })
    })
  })
}

test.describe('scanner on a phone', () => {
  const { viewport, deviceScaleFactor, isMobile, hasTouch, userAgent } = devices['iPhone 13']
  test.use({ viewport, deviceScaleFactor, isMobile, hasTouch, userAgent })

  test('launcher', async ({ page }) => {
    await page.goto('/scanner')
    await expect(page.getByText('CommerceOS Scanner')).toBeVisible()
    await page.screenshot({ path: 'e2e-screenshots/scanner-launcher.png' })
  })

  test('inventory search', async ({ page }) => {
    await page.goto('/scanner')
    await page.getByText('Inventory').click()
    await page.waitForLoadState('networkidle')
    await page.screenshot({ path: 'e2e-screenshots/scanner-inventory.png' })
  })
})
