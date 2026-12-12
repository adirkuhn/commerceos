import i18next from 'i18next'
import { useState } from 'react'
import { connectOpenRouteService } from '../api'
import { apiErrorText } from '../../api/apiErrorText'

export interface OpenRouteServiceConnectFormState {
  apiKey: string
  setApiKey: (v: string) => void
  error: string
  starting: boolean
  connect: (e: React.FormEvent) => Promise<void>
}

// The OpenRouteService connect form: the key is checked by the backend
// before it is saved. `onConnected` reloads the connection list; `onDone`
// closes the catalog once connected.
export function useOpenRouteServiceConnectForm(token: string, onConnected: () => void, onDone: () => void): OpenRouteServiceConnectFormState {
  const [apiKey, setApiKey] = useState('')
  const [error, setError] = useState('')
  const [starting, setStarting] = useState(false)

  const connect = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!token) return
    setError('')
    setStarting(true)
    try {
      await connectOpenRouteService(token, apiKey.trim())
      setStarting(false)
      onDone()
      onConnected()
    } catch (err) {
      setError(apiErrorText(err) ?? i18next.t('integrations:connect.failed'))
      setStarting(false)
    }
  }

  return { apiKey, setApiKey, error, starting, connect }
}
