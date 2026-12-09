import { useEffect, useState } from 'react'
import { BadgeCheck, CircleAlert, Loader2, ShieldQuestion } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { CodedApiError } from '../api/codedApiError'
import { useDateFormat } from '../format/DateFormatProvider'
import { checkVatNumber, getVatCheck, normalizeVatNumber } from './api'
import { useLookupAvailability } from './useLookupAvailability'
import type { VatCheck } from './types'

interface Props {
  vatNumber: string
  // Names the result line for the field it belongs to.
  id: string
}

// Wait this long after typing before showing the answer kept for the
// number (read from the shop's own records, not from VIES).
const SETTLE_MS = 400

// VatCheckButton checks the VAT number typed next to it with VIES, when
// VAT number checks are on, and shows the latest answer kept for it. It
// only asks VIES when clicked; saving the form never waits for it.
export function VatCheckButton({ vatNumber, id }: Props) {
  const { t } = useTranslation('lookups')
  const { formatDate } = useDateFormat()
  const { vies, token } = useLookupAvailability()
  const number = normalizeVatNumber(vatNumber)
  const [kept, setKept] = useState<{ number: string; check: VatCheck | null } | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<{ number: string; text: string; unavailable: boolean } | null>(null)

  useEffect(() => {
    if (!vies || !token || number.length < 4) return
    let live = true
    const timer = window.setTimeout(() => {
      getVatCheck(token, number)
        .then(c => { if (live) setKept({ number, check: c }) })
        .catch(() => { if (live) setKept({ number, check: null }) })
    }, SETTLE_MS)
    return () => { live = false; window.clearTimeout(timer) }
  }, [vies, token, number])

  if (!vies) return null

  async function check() {
    setBusy(true)
    setError(null)
    try {
      const c = await checkVatNumber(token, number)
      setKept({ number, check: c })
    } catch (err) {
      const unavailable = err instanceof CodedApiError && err.code === 'VIES_UNAVAILABLE'
      setError({ number, text: apiErrorText(err) ?? t('vat.failed'), unavailable })
    } finally {
      setBusy(false)
    }
  }

  const shown = kept?.number === number ? kept.check : null
  const failed = error?.number === number ? error : null
  const resultId = `${id}-vies`

  return (
    <div className="mt-1.5 space-y-1">
      <button type="button" onClick={() => void check()} disabled={busy || number.length < 4}
        aria-describedby={shown || failed ? resultId : undefined}
        className="inline-flex items-center gap-1 text-2xs font-medium text-accent hover:underline disabled:opacity-50 disabled:no-underline">
        {busy ? <Loader2 size={11} className="animate-spin" aria-hidden /> : <ShieldQuestion size={11} aria-hidden />}
        {busy ? t('vat.checking') : t('vat.check')}
      </button>
      <div id={resultId} role="status" className="text-2xs">
        {failed && (
          <p className={failed.unavailable ? 'text-warning' : 'text-danger'}>{failed.text}</p>
        )}
        {!failed && shown && shown.valid && (
          <p className="flex items-start gap-1 text-success">
            <BadgeCheck size={11} className="mt-px shrink-0" aria-hidden />
            <span>
              {t('vat.valid', { date: formatDate(shown.checked_at) })}
              {shown.name && <span className="block text-ink-3">{shown.name}</span>}
              {shown.address && <span className="block text-ink-4 whitespace-pre-line">{shown.address}</span>}
            </span>
          </p>
        )}
        {!failed && shown && !shown.valid && (
          <p className="flex items-center gap-1 text-danger">
            <CircleAlert size={11} aria-hidden /> {t('vat.invalid', { date: formatDate(shown.checked_at) })}
          </p>
        )}
      </div>
    </div>
  )
}
