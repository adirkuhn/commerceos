import { useId, useState } from 'react'
import { Gift, PackagePlus, X } from 'lucide-react'
import clsx from 'clsx'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import type { SKUCandidate } from '../pms/searchCandidates'
import { addedAs, priceMinorOf, priceText, sellingPrice } from './addItemPrice'

export interface AddItemInput {
  skuId: string
  name: string
  freebie: boolean
  quantity: number
  // Per-unit price for a paid new item; undefined for a freebie (a new
  // item at 0 is added as one).
  priceMinorUnits: number | undefined
}

interface AddItemPanelProps {
  busy: boolean
  resolveCode: (code: string) => Promise<{ sku_id: string; product_name: string; price_minor_units?: number }>
  // Finds products by name, SKU code or barcode when no code matches
  // exactly (#335); without it an unknown code is only an error.
  search?: (query: string) => Promise<SKUCandidate[]>
  onAdd: (input: AddItemInput) => void
  onClose: () => void
}

const inputClass = 'w-full px-3 py-2 text-xs rounded-lg bg-raised border border-line text-ink-2 outline-none focus:ring-1 focus:ring-focus'

// The packing screen's "Add item" panel: scan or search a product that
// isn't on the order and add it as a freebie or a paid new item, priced
// from what it sells for today (#335). A new item at 0 goes in as a
// freebie. Staged like every other order change -- it becomes a real line
// when packing finishes.
export function AddItemPanel({ busy, resolveCode, search, onAdd, onClose }: AddItemPanelProps) {
  const { t } = useTranslation(['packing', 'common'])
  const [code, setCode] = useState('')
  const [product, setProduct] = useState<{ skuId: string; name: string } | null>(null)
  const [candidates, setCandidates] = useState<SKUCandidate[]>([])
  const [finding, setFinding] = useState(false)
  const [error, setError] = useState('')
  const [freebie, setFreebie] = useState(true)
  const [quantity, setQuantity] = useState('1')
  const [price, setPrice] = useState('')
  const id = useId()
  const priceMinor = priceMinorOf(price)
  const asFree = !freebie && priceMinor === 0

  function pick(skuId: string, name: string, sells: number | undefined) {
    setProduct({ skuId, name })
    setPrice(sells ? priceText(sells) : '')
    setCandidates([])
    setCode('')
  }

  async function resolve() {
    const scanned = code.trim()
    if (!scanned) return
    setError('')
    setFinding(true)
    try {
      const r = await resolveCode(scanned)
      pick(r.sku_id, r.product_name, r.price_minor_units)
    } catch (err) {
      await findByName(scanned, err)
    } finally {
      setFinding(false)
    }
  }

  // No exact code: the products whose name, SKU or barcode match, or why
  // there are none.
  async function findByName(query: string, notFound: unknown) {
    if (!search) {
      setError(apiErrorText(notFound) ?? t('errors.scanNotRecognized'))
      return
    }
    try {
      const found = await search(query)
      if (found.length === 0) setError(apiErrorText(notFound) ?? t('errors.scanNotRecognized'))
      setCandidates(found)
    } catch (err) {
      setError(apiErrorText(err) ?? t('errors.scanNotRecognized'))
    }
  }

  function add() {
    if (!product) return
    onAdd({ skuId: product.skuId, name: product.name, quantity: Number(quantity), ...addedAs(freebie, priceMinor) })
  }

  return (
    <div className="w-80 border-l border-line bg-sunken flex flex-col shrink-0">
      <div className="flex items-center justify-between px-4 py-3 border-b border-line">
        <p className="text-xs font-semibold text-ink">{t('add.title')}</p>
        <button type="button" onClick={onClose} aria-label={t('common:actions.close')} className="p-1 -m-1 rounded text-ink-4 hover:text-ink-2 hover:bg-hover">
          <X size={14} />
        </button>
      </div>
      <div className="p-4 space-y-4">
        {!product ? (
          <>
            <p className="text-2xs text-ink-3">{t('add.scanHelp')}</p>
            <input
              type="text" value={code} onChange={e => setCode(e.target.value)}
              onKeyDown={e => e.key === 'Enter' && resolve()}
              placeholder={t('add.placeholder')} className={inputClass} autoFocus
            />
            {finding && <p className="text-2xs text-ink-4">{t('add.finding')}</p>}
            {error && <p role="alert" className="text-2xs text-danger">{error}</p>}
            {candidates.length > 0 && (
              <ul aria-label={t('add.results')} className="space-y-1">
                {candidates.map(c => (
                  <li key={c.sku.id}>
                    <button type="button" onClick={() => pick(c.sku.id, c.productName, sellingPrice(c.sku))}
                      className="w-full text-left px-3 py-2 rounded-lg bg-raised border border-line hover:bg-hover">
                      <span className="block text-xs text-ink">{c.productName}</span>
                      <span className="block text-2xs font-mono text-ink-4">{c.sku.sku_code}</span>
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </>
        ) : (
          <>
            <p className="text-xs text-ink">{product.name}</p>
            <div className="flex items-center rounded-lg border border-line overflow-hidden">
              <button aria-pressed={freebie}
                type="button" onClick={() => setFreebie(true)}
                className={clsx('flex-1 flex items-center justify-center gap-1 px-3 py-1.5 text-2xs font-medium', freebie ? 'bg-accent-solid text-white' : 'bg-raised text-ink-3')}
              >
                <Gift size={11} /> {t('add.freebie')}
              </button>
              <button aria-pressed={!freebie}
                type="button" onClick={() => setFreebie(false)}
                className={clsx('flex-1 flex items-center justify-center gap-1 px-3 py-1.5 text-2xs font-medium', !freebie ? 'bg-accent-solid text-white' : 'bg-raised text-ink-3')}
              >
                <PackagePlus size={11} /> {t('add.newItem')}
              </button>
            </div>
            <div>
              <label htmlFor={`${id}-qty`} className="block text-2xs font-medium text-ink-4 caps-label mb-1.5">{t('add.quantity')}</label>
              <input
                id={`${id}-qty`} type="number" min={1} value={quantity}
                onChange={e => setQuantity(e.target.value)} className={inputClass}
              />
            </div>
            {!freebie && (
              <div>
                <label htmlFor={`${id}-price`} className="block text-2xs font-medium text-ink-4 caps-label mb-1.5">{t('add.price')}</label>
                <input id={`${id}-price`} type="number" min={0} step="0.01" value={price} placeholder="0.00" onChange={e => setPrice(e.target.value)} className={inputClass} />
                {asFree && <p className="mt-1 text-2xs text-ink-4">{t('add.zeroIsFree')}</p>}
              </div>
            )}
            <button
              type="button" onClick={add} disabled={busy || !(Number(quantity) >= 1) || Number.isNaN(priceMinor) || priceMinor < 0}
              className="w-full px-3 py-2 rounded-lg bg-accent-solid text-white text-xs font-semibold hover:bg-accent-solid-hover disabled:opacity-50"
            >
              {asFree ? t('add.submitFree') : t('add.submit')}
            </button>
          </>
        )}
      </div>
    </div>
  )
}
