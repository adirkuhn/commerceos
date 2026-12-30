import i18next from 'i18next'
import { useEffect, useState } from 'react'
import * as api from '../api'
import { apiErrorText } from '../../api/apiErrorText'
import { isTemplateLanguage } from '../languages/templateTexts'
import { isSendableColor, LOOK_PREVIEW_DEFAULT } from '../look/brandColor'
import { useTemplateDefaults } from './useTemplateDefaults'

// Waits this long after the last change of the colour before asking.
export const PREVIEW_DELAY_MS = 300

// useEmailLookPreview is the built-in "Out for delivery" email in the
// shop's language, rendered by the server with color (unsaved; '' the
// shop's own) and the saved logo -- logoUrl only asks again when it
// changes. Nothing while enabled is false or the colour is not sendable.
export function useEmailLookPreview(token: string, color: string, logoUrl: string, enabled: boolean): { html: string; error: string } {
  const { defaults } = useTemplateDefaults(enabled ? token : '')
  const sample = defaults.find(d => d.key === LOOK_PREVIEW_DEFAULT)
  const [html, setHtml] = useState('')
  const [error, setError] = useState('')

  useEffect(() => {
    if (!enabled || !sample || !isSendableColor(color)) return
    let current = true
    const timer = setTimeout(() => {
      api.previewMessageTemplate(token, {
        trigger_subject: sample.trigger_subject, subject: sample.subject, body: sample.body, text_body: sample.text_body,
        language: isTemplateLanguage(sample.text_language) ? sample.text_language : undefined, brand_color: color,
      }).then(
        p => { if (current) { setHtml(p.html); setError('') } },
        err => { if (current) setError(apiErrorText(err) ?? i18next.t('common:status.error')) },
      )
    }, PREVIEW_DELAY_MS)
    return () => { current = false; clearTimeout(timer) }
  }, [token, sample, color, logoUrl, enabled])

  return { html, error }
}
