import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../../auth/AuthContext'
import { useCanWrite } from '../../auth/useCanWrite'
import { actionRules } from '../../auth/actionRules'
import { apiErrorText } from '../../api/apiErrorText'
import { useResource } from '../../routing/useResource'
import { useEmailLookPreview } from '../hooks/useEmailLookPreview'
import * as api from '../api'
import { isBrandColor, isSendableColor } from './brandColor'

// EmailLookPanel is the Message Center's "Email look" tab (#387): one main
// colour and one logo for every built-in customer email, in every
// language, with a preview of a built-in email as it would go out. It
// writes no template: never-edited templates keep getting better built-in
// words. Owners, admins and holders of messages.email_look.update change
// it, everyone else reads it.
export default function EmailLookPanel() {
  const { token } = useAuth()
  const { t } = useTranslation(['messages', 'common'])
  const canEdit = useCanWrite(actionRules('messageCenter.emailLook'))
  const canPreview = useCanWrite(actionRules('messageCenter.emailLookPreview'))
  const { data, setData, error: loadError } = useResource(() => api.getEmailLook(token ?? ''), [token])
  const [color, setColor] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [saved, setSaved] = useState(false)
  const file = useRef<HTMLInputElement>(null)
  const preview = useEmailLookPreview(token ?? '', color, data?.logo_url ?? '', canPreview && !!data)

  useEffect(() => { if (data) setColor(data.color) }, [data])

  async function run(change: () => Promise<Awaited<ReturnType<typeof api.getEmailLook>>>) {
    setError('')
    setSaved(false)
    setBusy(true)
    try {
      setData(await change())
      setSaved(true)
    } catch (err) {
      setError(apiErrorText(err) ?? t('common:status.error'))
    } finally {
      setBusy(false)
    }
  }

  const save = () => run(() => api.updateEmailLook(token ?? '', { color, remove_logo: false }))
  const removeLogo = () => run(() => api.updateEmailLook(token ?? '', { color: data?.color ?? '', remove_logo: true }))
  const upload = (f: File | undefined) => {
    if (f) void run(() => api.uploadEmailLookLogo(token ?? '', f))
    if (file.current) file.current.value = ''
  }
  const colorOK = isSendableColor(color)
  const swatch = isBrandColor(color) ? color : (data?.brand_color ?? '#1f2937')

  return (
    <div className="h-full overflow-y-auto">
      <div className="max-w-5xl p-5 grid gap-6 lg:grid-cols-[minmax(0,20rem)_1fr]">
        <section className="space-y-4 text-xs">
          <div>
            <h2 className="text-sm font-semibold text-ink">{t('look.title')}</h2>
            <p className="mt-1 text-ink-4">{t('look.hint')}</p>
          </div>
          {loadError && <p role="alert" className="text-danger">{loadError}</p>}

          <fieldset className="space-y-1.5" disabled={!canEdit || !data || busy}>
            <legend className="font-medium text-ink-2">{t('look.color')}</legend>
            <div className="flex items-center gap-2">
              <input type="color" value={swatch} aria-label={t('look.colorPicker')}
                onChange={e => setColor(e.target.value)} className="h-8 w-10 rounded border border-line bg-raised" />
              <input type="text" value={color} placeholder={data?.brand_color ?? '#1f2937'} aria-label={t('look.colorCode')}
                aria-invalid={!colorOK} onChange={e => setColor(e.target.value.trim())}
                className="h-8 w-28 px-2 rounded-md border border-line bg-raised font-mono text-ink" />
              {color !== '' && (
                <button type="button" onClick={() => setColor('')} className="text-accent hover:underline">{t('look.builtIn')}</button>
              )}
            </div>
            {!colorOK && <p className="text-danger">{t('look.colorInvalid')}</p>}
            <p className="text-2xs text-ink-4">{t('look.colorHint')}</p>
          </fieldset>

          <fieldset className="space-y-1.5" disabled={!canEdit || !data || busy}>
            <legend className="font-medium text-ink-2">{t('look.logo')}</legend>
            {data?.logo_url
              ? <img src={data.logo_url} alt={t('look.logoAlt')} className="h-10 w-auto max-w-[200px] rounded border border-line bg-white p-1" />
              : <p className="text-ink-4">{t('look.noLogo')}</p>}
            {canEdit && (
              <div className="flex items-center gap-3">
                <label className="text-accent hover:underline cursor-pointer">
                  {data?.logo_url ? t('look.replaceLogo') : t('look.uploadLogo')}
                  <input ref={file} type="file" accept="image/png,image/jpeg" className="sr-only"
                    onChange={e => upload(e.target.files?.[0])} />
                </label>
                {data?.logo_url && (
                  <button type="button" onClick={removeLogo} className="text-danger hover:underline">{t('look.removeLogo')}</button>
                )}
              </div>
            )}
            <p className="text-2xs text-ink-4">{t('look.logoHint')}</p>
          </fieldset>

          {canEdit && (
            <button type="button" onClick={save} disabled={busy || !data || !colorOK || color === data.color}
              className="h-7 px-3 rounded-md bg-accent-solid hover:bg-accent-solid-hover font-semibold text-white disabled:opacity-60">
              {t('look.save')}
            </button>
          )}
          {error && <p role="alert" className="text-danger">{error}</p>}
          {saved && <p role="status" className="text-success">{t('look.saved')}</p>}
        </section>

        {canPreview && (
          <section className="min-h-[32rem] flex flex-col rounded-xl border border-line overflow-hidden">
            <p className="px-3 py-2 text-2xs text-ink-4 border-b border-line bg-sunken">{t('look.previewHint')}</p>
            {preview.error && <p role="alert" className="px-3 py-2 text-xs text-danger">{preview.error}</p>}
            <iframe title={t('look.previewTitle')} srcDoc={preview.html} sandbox="" className="flex-1 w-full bg-white" />
          </section>
        )}
      </div>
    </div>
  )
}
