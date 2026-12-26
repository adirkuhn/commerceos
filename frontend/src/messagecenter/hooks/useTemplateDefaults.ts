import i18next from 'i18next'
import { useEffect, useState } from 'react'
import type { MessageTemplateDefault, TemplateLanguage } from '../types'
import * as api from '../api'
import { apiErrorText } from '../../api/apiErrorText'
import { isTemplateLanguage } from '../languages/templateTexts'

// useTemplateDefaults is the built-in templates, with the shop's language
// they come in (English until known) -- what a template without a
// language of its own is written in.
// loaded: the shop's language is known (or could not be): a form waits for
// it, so a template without a language is not taken for English.
export function useTemplateDefaults(token: string): { defaults: MessageTemplateDefault[]; shop: TemplateLanguage; loaded: boolean; error: string } {
  const [defaults, setDefaults] = useState<MessageTemplateDefault[]>([])
  const [loaded, setLoaded] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => {
    if (!token) return
    api.listMessageTemplateDefaults(token)
      .then(setDefaults, err => setError(apiErrorText(err) ?? i18next.t('common:status.error')))
      .finally(() => setLoaded(true))
  }, [token])
  const lang = defaults[0]?.text_language
  return { defaults, shop: isTemplateLanguage(lang) ? lang : 'en', loaded, error }
}
