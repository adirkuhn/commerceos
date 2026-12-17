import '@testing-library/jest-dom/vitest'
import { afterAll, afterEach, vi } from 'vitest'
import { cleanup, configure } from '@testing-library/react'
import i18next from 'i18next'
import { initI18n } from '../i18n/i18n'

// Tests render the admin in English unless they switch language -- and a
// switch (by a test, or by saving a company language) ends with the test.
initI18n('en')
afterEach(async () => {
  if (i18next.language !== 'en') await i18next.changeLanguage('en')
})

// findBy*/waitFor default to 1s. Pages now navigate through a data router
// (view state lives in the URL), whose updates commit in a React
// transition -- under a full parallel run that can take longer than 1s on
// a loaded machine, which showed up as intermittent timeouts in tests
// that pass on their own. 3s keeps real failures fast enough to notice;
// off CI, on a machine shared with other work, three times that (the
// slack of testTimeout in vite.config.ts, GitHub issue 128).
configure({ asyncUtilTimeout: 3000 * Number(import.meta.env.TEST_TIMEOUT_SLACK ?? 1) })

// Under jsdom, AbortController/AbortSignal are jsdom's, but Request is
// Node's (undici). Newer Node versions reject a foreign signal ("Expected
// signal to be an instance of AbortSignal"), which broke every data-router
// navigation in tests. Tests never abort a router request, so the signal is
// dropped before it reaches undici.
if (typeof window !== 'undefined' && typeof globalThis.Request === 'function') {
  const NodeRequest = globalThis.Request
  globalThis.Request = class extends NodeRequest {
    constructor(input: RequestInfo | URL, init?: RequestInit) {
      if (init?.signal) {
        const { signal: _signal, ...rest } = init
        super(input, rest)
      } else {
        super(input, init)
      }
    }
  } as typeof Request
}

// Company lookups (VIES, KVK) are optional extras on many forms: off in
// every test unless the test mocks this hook itself to switch them on.
vi.mock('../lookups/useLookupAvailability', () => ({
  useLookupAvailability: () => ({ vies: false, kvk: false, token: '' }),
  forgetLookupAvailability: () => {},
}))

// The set-up checklist and the timezone banner load on their own on Today
// and in the app frame: quiet in every test unless the test unmocks them.
vi.mock('../setup/useSetupChecklist', () => ({
  useSetupChecklist: () => ({ data: null, error: null, busy: false, run: async () => {} }),
}))
vi.mock('../setup/TimezoneBanner', () => ({ TimezoneBanner: () => null }))

// Custom fields load on their own on every record page: quiet in every
// test unless the test unmocks them (customfields/__tests__).
vi.mock('../customfields/CustomFieldsPanel', () => ({ CustomFieldsPanel: () => null, MyCustomFieldsPanel: () => null }))

// The shop's own-delivery settings load on their own wherever a label or
// an order is shown: empty in every test unless the test unmocks them
// (deliveries/__tests__) or mocks this hook with its own settings.
// One object for every render, like the real hook's state.
vi.mock('../deliveries/useDeliverySettings', () => {
  const quiet = {
    settings: { own_delivery_methods: [], cold_chain_category_ids: [] },
    enabled: true,
    loading: false, error: null, save: async () => {},
  }
  return { useDeliverySettings: () => quiet }
})

// The order list asks which courier each order is given to; most tests
// don't care. A test that does vi.unmock's this and mocks courierApi.
vi.mock('../deliveries/couriers/useOrderCouriers', () => {
  const none = { couriers: [], names: new Map(), courierOf: new Map(), refresh: () => {} }
  return { useOrderCouriers: () => none }
})

// Unit and component tests must never reach the network: a real request is
// slow, flaky and depends on whatever answers at VITE_API_BASE_URL. Any fetch
// a test did not mock (vi.mock of the api module, or vi.stubGlobal('fetch'))
// lands here: the call rejects, and the test that made it fails afterwards
// even if the app code swallowed the rejection. vi.stubGlobal/unstubAllGlobals
// save and restore this guard, so tests that stub fetch keep working.
const unmockedFetches: string[] = []
globalThis.fetch = ((input: RequestInfo | URL) => {
  const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url
  unmockedFetches.push(url)
  return Promise.reject(new Error(`unmocked fetch: ${url}`))
}) as typeof fetch

function failOnUnmockedFetches() {
  if (unmockedFetches.length === 0) return
  const urls = unmockedFetches.splice(0)
  throw new Error(`unmocked fetch: ${urls.join(', ')} -- mock the api module or stub fetch in this test`)
}

afterEach(() => {
  cleanup()
  failOnUnmockedFetches()
})
afterAll(failOnUnmockedFetches)
