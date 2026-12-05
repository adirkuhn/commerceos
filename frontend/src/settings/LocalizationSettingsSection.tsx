import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { useTenantSettings } from './hooks/useTenantSettings'
import { useApplyDateFormatSettings } from '../format/DateFormatProvider'
import { CURRENCY_CODES, currencyOptions } from './currencyOptions'
import { applyCompanyLanguage } from '../i18n/i18n'
import { DEFAULT_LOCALE, LOCALE_NAMES, LOCALES } from '../i18n/locale'
import { apiErrorText } from '../api/apiErrorText'
import { browserTimeZone } from '../setup/timezone'
import { notifySetupChanged } from '../setup/events'

// ── Localization settings section ─────────────────────────────────────────────

const TIMEZONE_OPTIONS = [
  { value: 'Europe/Amsterdam', label: 'Europe/Amsterdam (UTC+2)' },
  { value: 'Europe/London', label: 'Europe/London (UTC+1)' },
  { value: 'Europe/Paris', label: 'Europe/Paris (UTC+2)' },
  { value: 'America/New_York', label: 'America/New_York (UTC-4)' },
]

// The zones offered: the usual ones, plus the browser's and the saved one
// when they are not among them.
export function timezoneOptions(...extra: (string | null | undefined)[]): { value: string; label: string }[] {
  const out = [...TIMEZONE_OPTIONS]
  for (const z of extra) {
    if (z && !out.some(o => o.value === z)) out.push({ value: z, label: z })
  }
  return out
}

const DATE_FORMAT_OPTIONS = [
  { value: 'DD/MM/YYYY', label: 'DD/MM/YYYY' },
  { value: 'MM/DD/YYYY', label: 'MM/DD/YYYY' },
  { value: 'YYYY-MM-DD', label: 'YYYY-MM-DD' },
]

// Named in each language itself, like any language picker.
const LANGUAGE_OPTIONS = LOCALES.map(l => ({ value: l, label: LOCALE_NAMES[l] }))

export function LocalizationSettingsSection() {
  const { token } = useAuth()
  const { settings, loading, error, save } = useTenantSettings(token ?? '')
  const applyDateFormat = useApplyDateFormatSettings()
  const { t } = useTranslation(['settings', 'common'])

  const [defaultCurrency, setDefaultCurrency] = useState<string>(CURRENCY_CODES[0])
  // A shop without a timezone gets the browser's preselected.
  const browserZone = browserTimeZone()
  const [timezone, setTimezone] = useState(browserZone ?? TIMEZONE_OPTIONS[0].value)
  const [dateFormat, setDateFormat] = useState(DATE_FORMAT_OPTIONS[0].value)
  const [language, setLanguage] = useState<string>(DEFAULT_LOCALE)
  const [hydrated, setHydrated] = useState(false)
  const [saving, setSaving] = useState(false)
  const [saveError, setSaveError] = useState('')
  const [saved, setSaved] = useState(false)

  if (!hydrated && settings) {
    if (settings.default_currency) setDefaultCurrency(settings.default_currency)
    if (settings.timezone) setTimezone(settings.timezone)
    if (settings.date_format) setDateFormat(settings.date_format)
    if (settings.language) setLanguage(settings.language)
    setHydrated(true)
  }

  async function handleSave() {
    setSaving(true)
    setSaveError('')
    setSaved(false)
    try {
      const next = await save({ default_currency: defaultCurrency, timezone, date_format: dateFormat, language })
      applyDateFormat(next)
      await applyCompanyLanguage(next.language)
      notifySetupChanged()
      setSaved(true)
    } catch (err) {
      setSaveError(apiErrorText(err) ?? t('saveFailed'))
    } finally {
      setSaving(false)
    }
  }

  const fields: { id: string; label: string; value: string; onChange: (v: string) => void; options: { value: string; label: string }[]; help?: string }[] = [
    { id: 'localization-currency', label: t('localization.defaultCurrency'), value: defaultCurrency, onChange: setDefaultCurrency, options: currencyOptions() },
    { id: 'localization-timezone', label: t('localization.timezone'), value: timezone, onChange: setTimezone, options: timezoneOptions(browserZone, settings?.timezone),
      help: settings && !settings.timezone ? t('localization.timezoneUnset') : undefined },
    { id: 'localization-date-format', label: t('localization.dateFormat'), value: dateFormat, onChange: setDateFormat, options: DATE_FORMAT_OPTIONS },
    { id: 'localization-language', label: t('localization.language'), value: language, onChange: setLanguage, options: LANGUAGE_OPTIONS, help: t('localization.languageHelp') },
  ]

  return (
    <div className="max-w-2xl space-y-6">
      <div>
        <h2 className="text-base font-semibold text-ink mb-1">{t('localization.title')}</h2>
        <p className="text-xs text-ink-4">{t('localization.subtitle')}</p>
      </div>
      {loading && <p className="text-xs text-ink-4">{t('common:status.loading')}</p>}
      <div className="space-y-4">
        {fields.map(({ id, label, value, onChange, options, help }) => (
          <div key={id}>
            <label htmlFor={id} className="block text-xs font-medium text-ink-2 mb-1.5">{label}</label>
            <select
              id={id}
              value={value}
              onChange={e => { onChange(e.target.value); setSaved(false) }}
              className="w-full px-3 py-2 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus"
            >
              {options.map(o => <option key={o.value} value={o.value}>{o.label}</option>)}
            </select>
            {help && <p className="mt-1 text-2xs text-ink-4">{help}</p>}
          </div>
        ))}
      </div>
      {(error || saveError) && <p className="text-xs text-danger">{error || saveError}</p>}
      {saved && <p className="text-xs text-success">{t('savedMessage')}</p>}
      <button
        onClick={handleSave}
        disabled={saving}
        className="px-4 py-2 rounded-lg bg-accent-solid text-white text-xs font-medium hover:bg-accent-solid-hover disabled:opacity-50"
      >
        {saving ? t('common:actions.saving') : t('common:actions.saveChanges')}
      </button>
    </div>
  )
}
