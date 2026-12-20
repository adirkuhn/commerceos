import { createHash, randomBytes, randomUUID } from 'node:crypto'
import { test, expect, api, API_BASE_URL } from './fixtures'

// Settings > Mobile app and the phone sign-in, against the real backend:
// a phone is connected the way the app does it (authorization as the
// signed-in owner, then the public code exchange), shows in the Phones
// list, is revoked there, and its next session is refused.

function pkce() {
  const verifier = randomBytes(32).toString('base64url')
  const challenge = createHash('sha256').update(verifier).digest('base64url')
  return { verifier, challenge }
}

test.describe('mobile app', () => {
  test('shows how to connect, lists the phone and revokes it', async ({ page, request, token }) => {
    const name = `E2E phone ${randomUUID().slice(0, 8)}`
    const { verifier, challenge } = pkce()
    const { code } = await api<{ code: string }>(request, token, '/iam/devices/authorizations', {
      method: 'POST', body: { code_challenge: challenge, device_name: name },
    })
    const exchanged = await request.post(`${API_BASE_URL}/iam/devices/token`, { data: { code, code_verifier: verifier } })
    expect(exchanged.ok()).toBe(true)
    const { device_token: deviceToken } = (await exchanged.json()).data as { device_token: string }
    // A code works once.
    const again = await request.post(`${API_BASE_URL}/iam/devices/token`, { data: { code, code_verifier: verifier } })
    expect(again.status()).toBe(400)

    await page.goto('/settings/mobile-app')
    await expect(page.getByRole('heading', { name: 'Mobile app', level: 2 })).toBeVisible()
    await expect(page.getByRole('img', { name: 'QR code to connect the CommerceOS app' })).toBeVisible()
    await expect(page.getByTestId('mobile-server-address')).toHaveText(new URL(API_BASE_URL).origin)
    const phones = page.getByRole('region', { name: 'Phones' })
    await expect(phones.getByText(name)).toBeVisible()
    await page.screenshot({ path: 'e2e-screenshots/mobile-app.png', fullPage: true })

    await phones.getByRole('button', { name: `Revoke ${name}` }).click()
    await page.getByRole('alertdialog').getByRole('button', { name: 'Revoke' }).click()
    await expect(phones.getByRole('button', { name: `Revoke ${name}` })).toHaveCount(0)

    const session = await request.post(`${API_BASE_URL}/iam/devices/session`, { data: { device_token: deviceToken } })
    expect(session.status()).toBe(401)
    expect((await session.json()).error.code).toBe('DEVICE_REVOKED')
  })

  test('the sign-in page refuses another redirect', async ({ page }) => {
    const { challenge } = pkce()
    await page.goto(`/mobile-login?challenge=${challenge}&device_name=Pixel&redirect=${encodeURIComponent('https://example.com/steal')}`)
    await expect(page.getByRole('alert')).toContainText('not from the CommerceOS app')
    await expect(page.getByRole('button', { name: 'Connect phone' })).toHaveCount(0)
  })
})
