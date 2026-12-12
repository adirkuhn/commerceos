import i18next from 'i18next'
import { useState } from 'react'
import * as api from '../api'
import { apiErrorText } from '../../api/apiErrorText'

export interface TestResult {
  id: string
  ok: boolean
  message: string
}

// The test call per provider; any other provider uses the generic
// connection test.
const TEST_BY_PROVIDER: Record<string, (token: string, id: string) => Promise<unknown>> = {
  openrouteservice: (token, id) => api.testOpenRouteService(token, id),
}

// Per-card "Test" button: which connection is being tested and the last
// result (shown on that connection's card). Reloads the list afterwards
// since a test can flip a connection's status.
export function useTestConnection(token: string, onTested: () => void) {
  const [testingId, setTestingId] = useState<string | null>(null)
  const [testResult, setTestResult] = useState<TestResult | null>(null)

  const test = async (id: string, provider = '') => {
    if (!token) return
    setTestingId(id)
    setTestResult(null)
    try {
      await (TEST_BY_PROVIDER[provider] ?? api.testConnection)(token, id)
      setTestResult({ id, ok: true, message: i18next.t('integrations:test.ok') })
    } catch (err) {
      setTestResult({ id, ok: false, message: apiErrorText(err) ?? i18next.t('integrations:test.failed') })
    } finally {
      setTestingId(null)
      onTested()
    }
  }

  return { testingId, testResult, test }
}
