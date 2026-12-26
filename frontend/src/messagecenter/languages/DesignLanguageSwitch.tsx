import { useTranslation } from 'react-i18next'
import type { TemplateLanguage } from '../types'
import { LANGUAGE_NAME_KEYS, TEMPLATE_LANGUAGES } from './templateTexts'

// DesignLanguageSwitch picks which language's email the visual editor
// designs; a missing one says so.
export function DesignLanguageSwitch({ value, missing, onChange }: { value: TemplateLanguage; missing: TemplateLanguage[]; onChange: (l: TemplateLanguage) => void }) {
  const { t } = useTranslation('messages')
  return (
    <label className="flex items-center gap-2 text-xs text-ink-3">
      {t('languages.designLanguage')}
      <select value={value} onChange={e => onChange(e.target.value as TemplateLanguage)}
        className="px-2 py-1.5 rounded-lg bg-sunken border border-line text-xs text-ink-2">
        {TEMPLATE_LANGUAGES.map(l => (
          <option key={l} value={l}>
            {t(`languages.${LANGUAGE_NAME_KEYS[l]}`)}{missing.includes(l) ? ` (${t('languages.missing')})` : ''}
          </option>
        ))}
      </select>
    </label>
  )
}
