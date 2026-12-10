import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { SearchSelect } from '../../components/common/SearchSelect'
import { methodOptionLabel, remainingMethods } from './shippingMethods'
import type { UsedShippingMethod } from '../../oms/types'

const INPUT = 'w-48 px-2.5 py-1.5 text-xs rounded-lg bg-surface border border-line text-ink font-mono outline-none focus-visible:ring-2 focus-visible:ring-focus/60'

// Picks one of the shop's shipping methods by name, leaving out the ones
// already taken. A method no order used yet can still be typed by id.
export function ShippingMethodSelect({ methods, taken, onPick, label, disabled }: {
  methods: UsedShippingMethod[]
  taken: string[]
  onPick: (method: string) => void
  // The button's text and accessible name, e.g. "Add a shipping method".
  label: string
  disabled?: boolean
}) {
  const { t } = useTranslation('common')
  const [typing, setTyping] = useState(false)
  const [typed, setTyped] = useState('')
  const options = remainingMethods(methods, taken).map(m => ({ id: m.method, label: methodOptionLabel(m) }))

  function addTyped() {
    const method = typed.trim()
    if (!method || taken.includes(method)) return
    onPick(method)
    setTyped('')
    setTyping(false)
  }

  if (typing) {
    return (
      <span className="flex items-center gap-2">
        <input autoFocus aria-label={t('shippingMethods.typeId')} placeholder={t('shippingMethods.typeIdPlaceholder')} value={typed}
          onChange={e => setTyped(e.target.value)} onKeyDown={e => { if (e.key === 'Enter') { e.preventDefault(); addTyped() } }} className={INPUT} />
        <button type="button" onClick={addTyped} disabled={!typed.trim()} className="px-2.5 py-1.5 rounded-lg bg-fill text-xs font-medium text-ink-2 hover:bg-hover disabled:opacity-50">{t('actions.add')}</button>
        <button type="button" onClick={() => setTyping(false)} className="px-2 py-1.5 text-xs text-ink-3 hover:text-ink">{t('actions.cancel')}</button>
      </span>
    )
  }
  if (disabled) return null
  return (
    <div className="w-72">
      <SearchSelect value={null} options={options} onChange={onPick} label={label} placeholder={`+ ${label}`}
        className="px-3 py-2 rounded-lg border border-dashed border-line bg-surface text-xs font-medium hover:border-accent hover:text-ink-2"
        searchLabel={t('shippingMethods.search')} noMatches={t('shippingMethods.none')}
        action={{ label: t('shippingMethods.typeId'), onSelect: () => setTyping(true) }} />
    </div>
  )
}
