import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Check, Copy } from 'lucide-react'
import { Money } from '../format/amountVisibility'
import { wholeEuros } from './taxValues'

// CopyAmount shows an amount and copies it in whole euros, as the return
// takes it.
export function CopyAmount({ minor, currency, label }: { minor: number; currency: string; label: string }) {
  const { t } = useTranslation('owners')
  const [copied, setCopied] = useState(false)
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(wholeEuros(minor))
      setCopied(true)
      setTimeout(() => setCopied(false), 1500)
    } catch {
      // No clipboard (insecure page, refused): the amount is on screen to copy by hand.
      setCopied(false)
    }
  }
  return (
    <span className="inline-flex items-center gap-1.5 tabular-nums">
      <Money minor={minor} currency={currency} />
      <button type="button" onClick={copy} aria-label={t('incomeTax.copy', { label })} title={t('incomeTax.copyHint')}
        className="text-ink-4 hover:text-ink-2">
        {copied ? <Check size={12} aria-hidden /> : <Copy size={12} aria-hidden />}
      </button>
    </span>
  )
}
