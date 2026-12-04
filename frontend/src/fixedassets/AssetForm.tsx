import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { amountText, input, label, primary, secondary } from '../bank/ui'
import type { LedgerAccount } from '../bookkeeping/types'
import { parseMinor } from '../invoices/numbers'
import { AccountSelect } from '../journal/AccountSelect'
import { createAsset, updateAsset, type AssetInput, type FixedAsset, type FixedAssetDetail, type PurchaseLine } from './api'

/** What a new asset starts with: blank, or a booked purchase line's. */
export interface AssetDraft {
  name?: string
  purchaseDate?: string
  costMinor?: number
  purchaseLine?: PurchaseLine
}

const month = (day: string) => day.slice(0, 7)

// AssetForm adds a fixed asset or changes one the shop still has. The
// accounts left empty take the fixed asset accounts; the first month
// written off defaults to the month it was bought.
export function AssetForm({ token, accounts, asset, draft, onSaved, onCancel }: {
  token: string
  accounts: LedgerAccount[]
  asset?: FixedAsset
  draft?: AssetDraft
  onSaved: (a: FixedAssetDetail) => void
  onCancel: () => void
}) {
  const { t } = useTranslation('journal')
  const [name, setName] = useState(asset?.name ?? draft?.name ?? '')
  const [description, setDescription] = useState(asset?.description ?? '')
  const [purchaseDate, setPurchaseDate] = useState(asset?.purchase_date ?? draft?.purchaseDate ?? '')
  const [cost, setCost] = useState(asset ? amountText(asset.cost_minor) : draft?.costMinor ? amountText(draft.costMinor) : '')
  const [residual, setResidual] = useState(asset ? amountText(asset.residual_minor) : '0.00')
  const [life, setLife] = useState(String(asset?.life_months ?? 60))
  const [start, setStart] = useState(asset ? month(asset.start_month) : '')
  const [assetAccount, setAssetAccount] = useState(asset?.asset_account_id ?? '')
  const [depAccount, setDepAccount] = useState(asset?.depreciation_account_id ?? '')
  const [expAccount, setExpAccount] = useState(asset?.expense_account_id ?? '')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const line = asset?.purchase_line ?? draft?.purchaseLine ?? null

  const costMinor = parseMinor(cost)
  const residualMinor = parseMinor(residual)
  const months = Number(life)
  const monthly = costMinor !== null && residualMinor !== null && months > 0 ? Math.round((costMinor - residualMinor) / months) : null

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (costMinor === null || residualMinor === null) {
      setError(t('assets.form.badAmount'))
      return
    }
    const body: AssetInput = {
      name: name.trim(), description: description.trim(), purchase_date: purchaseDate, cost_minor: costMinor, residual_minor: residualMinor,
      life_months: months, purchase_line: line,
      ...(start ? { start_month: `${start}-01` } : {}),
      ...(assetAccount ? { asset_account_id: assetAccount } : {}),
      ...(depAccount ? { depreciation_account_id: depAccount } : {}),
      ...(expAccount ? { expense_account_id: expAccount } : {}),
    }
    setSaving(true)
    setError('')
    try {
      onSaved(asset ? await updateAsset(token, asset.id, body) : await createAsset(token, body))
    } catch (err) {
      setError(apiErrorText(err) ?? t('assets.saveFailed'))
    } finally {
      setSaving(false)
    }
  }

  return (
    <form onSubmit={submit} className="space-y-4 max-w-2xl" data-testid="asset-form">
      {line && <p className="text-xs text-ink-3">{t('assets.form.fromLine')}</p>}
      <div>
        <label htmlFor="asset-name" className={label}>{t('assets.form.name')}</label>
        <input id="asset-name" required maxLength={200} value={name} onChange={e => setName(e.target.value)} className={input} />
      </div>
      <div>
        <label htmlFor="asset-description" className={label}>{t('assets.form.description')}</label>
        <textarea id="asset-description" maxLength={2000} rows={2} value={description} onChange={e => setDescription(e.target.value)} className={input} />
      </div>
      <div className="grid gap-3 sm:grid-cols-3">
        <div>
          <label htmlFor="asset-date" className={label}>{t('assets.form.purchaseDate')}</label>
          <input id="asset-date" type="date" required value={purchaseDate} onChange={e => setPurchaseDate(e.target.value)} className={input} />
        </div>
        <div>
          <label htmlFor="asset-cost" className={label}>{t('assets.form.cost')}</label>
          <input id="asset-cost" required inputMode="decimal" value={cost} onChange={e => setCost(e.target.value)} className={`${input} text-right tabular-nums`} />
        </div>
        <div>
          <label htmlFor="asset-residual" className={label}>{t('assets.form.residual')}</label>
          <input id="asset-residual" inputMode="decimal" value={residual} onChange={e => setResidual(e.target.value)} className={`${input} text-right tabular-nums`} />
        </div>
        <div>
          <label htmlFor="asset-life" className={label}>{t('assets.form.life')}</label>
          <input id="asset-life" type="number" required min={1} max={1200} value={life} onChange={e => setLife(e.target.value)} className={`${input} text-right tabular-nums`} />
          {months >= 12 && <p className="mt-0.5 text-2xs text-ink-4">{t('assets.form.years', { count: Math.round((months / 12) * 10) / 10 })}</p>}
        </div>
        <div>
          <label htmlFor="asset-start" className={label}>{t('assets.form.start')}</label>
          <input id="asset-start" type="month" value={start} min={purchaseDate ? month(purchaseDate) : undefined} onChange={e => setStart(e.target.value)} className={input} />
          <p className="mt-0.5 text-2xs text-ink-4">{t('assets.form.startHelp')}</p>
        </div>
        <div className="self-center text-xs text-ink-3" data-testid="asset-monthly">
          {monthly !== null && monthly >= 0 && t('assets.form.monthly', { amount: amountText(monthly) })}
        </div>
      </div>
      <fieldset className="space-y-2">
        <legend className="text-xs font-medium text-ink-2">{t('assets.form.accounts')}</legend>
        <p className="text-2xs text-ink-4">{t('assets.form.accountsHelp')}</p>
        <div className="grid gap-3 sm:grid-cols-3">
          {([['asset', assetAccount, setAssetAccount], ['depreciation', depAccount, setDepAccount], ['expense', expAccount, setExpAccount]] as const)
            .map(([key, value, set]) => (
              <div key={key}>
                <span className={label}>{t(`assets.form.account.${key}`)}</span>
                <AccountSelect id={`asset-account-${key}`} label={t(`assets.form.account.${key}`)} accounts={accounts} value={value}
                  onChange={set} placeholder={t('assets.form.defaultAccount')} />
              </div>
            ))}
        </div>
      </fieldset>
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      <div className="flex gap-2">
        <button type="submit" className={primary} disabled={saving}>{saving ? t('assets.saving') : asset ? t('assets.form.save') : t('assets.form.add')}</button>
        <button type="button" className={secondary} onClick={onCancel} disabled={saving}>{t('assets.cancel')}</button>
      </div>
    </form>
  )
}
