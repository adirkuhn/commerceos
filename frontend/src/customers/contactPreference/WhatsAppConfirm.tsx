import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../../api/apiErrorText'
import { useDateFormat } from '../../format/DateFormatProvider'
import type { PhoneLink, PhoneVerification } from '../api'
import type { Customer } from '../types'

// The calls confirming and stopping a customer's WhatsApp number (#344).
export interface WhatsAppCalls {
  link: () => Promise<PhoneLink>
  sendCode: (phone: string) => Promise<PhoneVerification>
  confirm: (verificationId: string, code: string) => Promise<Customer>
  stop: () => Promise<Customer>
}

const button = 'px-2.5 py-1 rounded-lg border border-line text-ink-2 hover:bg-hover disabled:opacity-50'

// WhatsAppConfirm confirms the customer's WhatsApp number: a link the
// customer opens and sends (the main way), or a code staff read out on the
// phone. With a confirmed number it offers Stop WhatsApp instead.
// canConfirm/canStop hide what the user may not do; onChanged gets the
// customer after a confirmation or a stop.
export function WhatsAppConfirm({ customer, calls, canConfirm, canStop, onChanged }: {
  customer: Customer
  calls: WhatsAppCalls
  canConfirm: boolean
  canStop: boolean
  onChanged: (customer: Customer) => void
}) {
  const { t } = useTranslation('customers')
  const { formatDateTime } = useDateFormat()
  const [link, setLink] = useState<PhoneLink | null>(null)
  const [copied, setCopied] = useState(false)
  const [mode, setMode] = useState<'idle' | 'phone' | 'code'>('idle')
  const [phone, setPhone] = useState(customer.whatsapp_number ? `+${customer.whatsapp_number}` : '')
  const [verification, setVerification] = useState<PhoneVerification | null>(null)
  const [code, setCode] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function run<T>(call: () => Promise<T>, then: (v: T) => void) {
    setBusy(true)
    setError('')
    try {
      then(await call())
    } catch (e) {
      setError(apiErrorText(e) ?? String(e))
    } finally {
      setBusy(false)
    }
  }

  async function copy(url: string) {
    try {
      await navigator.clipboard.writeText(url)
      setCopied(true)
    } catch (e) {
      setError(String(e))
    }
  }

  if (customer.whatsapp_confirmed) {
    if (!canStop) return null
    return (
      <div className="space-y-1">
        <button type="button" className={button} disabled={busy}
          onClick={() => run(calls.stop, c => onChanged(c))}>{t('contactPreference.confirm.stop')}</button>
        <p className="text-ink-4">{t('contactPreference.confirm.stopHint')}</p>
        {error && <p role="alert" className="text-danger">{error}</p>}
      </div>
    )
  }
  if (!canConfirm) return null

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap gap-2">
        <button type="button" className={button} disabled={busy}
          onClick={() => run(calls.link, l => { setLink(l); setCopied(false) })}>{t('contactPreference.confirm.byLink')}</button>
        {mode === 'idle' && (
          <button type="button" className={button} disabled={busy} onClick={() => setMode('phone')}>{t('contactPreference.confirm.byCode')}</button>
        )}
      </div>

      {link && (
        <div className="rounded-lg bg-sunken p-2 space-y-1">
          <p className="text-ink-3">{t('contactPreference.confirm.linkHint', { date: formatDateTime(link.expires_at) })}</p>
          <p className="font-mono text-ink break-all">{link.url}</p>
          <div className="flex gap-2">
            <button type="button" className={button} onClick={() => copy(link.url)}>
              {copied ? t('contactPreference.confirm.copied') : t('contactPreference.confirm.copy')}
            </button>
            <a href={link.url} target="_blank" rel="noreferrer" className={button}>{t('contactPreference.confirm.open')}</a>
          </div>
        </div>
      )}

      {mode === 'phone' && (
        <form className="flex gap-2 items-end" onSubmit={e => {
          e.preventDefault()
          run(() => calls.sendCode(phone.trim()), v => { setVerification(v); setMode('code') })
        }}>
          <div className="flex-1">
            <label htmlFor="wa-confirm-phone" className="block text-ink-3">{t('contactPreference.confirm.phone')}</label>
            <input id="wa-confirm-phone" type="tel" value={phone} onChange={e => setPhone(e.target.value)} placeholder="+31 6 12345678"
              className="w-full px-2 py-1.5 rounded-lg bg-raised border border-line text-ink font-mono outline-none focus:ring-1 focus:ring-focus" />
          </div>
          <button type="submit" className={button} disabled={busy || phone.trim() === ''}>{t('contactPreference.confirm.send')}</button>
        </form>
      )}

      {mode === 'code' && verification && (
        <form className="flex gap-2 items-end" onSubmit={e => {
          e.preventDefault()
          run(() => calls.confirm(verification.id, code.trim()), c => { setMode('idle'); setCode(''); onChanged(c) })
        }}>
          <div className="flex-1">
            <label htmlFor="wa-confirm-code" className="block text-ink-3">{t('contactPreference.confirm.code', { phone: `+${verification.phone}` })}</label>
            <input id="wa-confirm-code" inputMode="numeric" autoComplete="one-time-code" maxLength={6} value={code}
              onChange={e => setCode(e.target.value.replace(/\D/g, ''))}
              className="w-full px-2 py-1.5 rounded-lg bg-raised border border-line text-ink font-mono tracking-widest outline-none focus:ring-1 focus:ring-focus" />
          </div>
          <button type="submit" className={button} disabled={busy || code.length !== 6}>{t('contactPreference.confirm.submit')}</button>
          <button type="button" className={button} disabled={busy} onClick={() => setMode('phone')}>{t('contactPreference.confirm.again')}</button>
        </form>
      )}

      {error && <p role="alert" className="text-danger">{error}</p>}
    </div>
  )
}
