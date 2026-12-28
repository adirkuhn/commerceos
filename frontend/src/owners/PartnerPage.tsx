import { useEffect, useState, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router-dom'
import { Archive, ArrowLeft, Pencil } from 'lucide-react'
import { apiErrorText } from '../api/apiErrorText'
import { useConfirm } from '../components/common/useConfirm'
import { useDateFormat } from '../format/DateFormatProvider'
import { secondary } from '../bank/ui'
import type { LedgerAccount } from '../bookkeeping/types'
import { archivePartner, getPartner, updatePartner } from './api'
import { PARTNERS_PATH, partnerEditPath, partnerPath } from './ownersPaths'
import { PartnerForm } from './PartnerForm'
import type { Partner } from './types'

// PartnerPage (/bookkeeping/partners/<id>, editing at .../edit): one
// partner, their days and their equity accounts.
export function PartnerPage({ token, id, editing, accounts, canPost, onAccountsStale }: {
  token: string
  id: string
  editing: boolean
  accounts: LedgerAccount[]
  canPost: boolean
  // The chart was read before this partner's accounts were made: read it
  // again so they show by name.
  onAccountsStale?: () => void
}) {
  const { t } = useTranslation('owners')
  const { formatDate } = useDateFormat()
  const navigate = useNavigate()
  const { confirm, confirmDialog } = useConfirm()
  const [partner, setPartner] = useState<Partner | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    let live = true
    getPartner(token, id).then(p => { if (live) setPartner(p) }, e => { if (live) setError(apiErrorText(e) ?? t('failed')) })
    return () => { live = false }
  }, [token, id, t])

  const archive = async () => {
    if (!partner) return
    const ok = await confirm({ title: t('partner.archiveTitle', { name: partner.name }), message: t('partner.archiveMessage'),
      confirmLabel: t('partner.archive'), destructive: true })
    if (!ok) return
    try {
      setPartner(await archivePartner(token, id))
    } catch (e) {
      setError(apiErrorText(e) ?? t('failed'))
    }
  }

  const stale = !!partner && [partner.capital_account_id, partner.deposits_account_id, partner.withdrawals_account_id]
    .some(a => !accounts.some(x => x.id === a))
  const asked = useRef(false)
  useEffect(() => {
    if (stale && !asked.current && onAccountsStale) {
      asked.current = true
      onAccountsStale()
    }
  }, [stale, onAccountsStale])

  const account = (accountId: string) => {
    const a = accounts.find(x => x.id === accountId)
    return a ? `${a.code} ${a.name}` : accountId
  }

  return (
    <div className="flex flex-col h-full overflow-auto">
      {confirmDialog}
      <div className="flex flex-wrap items-center gap-3 px-5 py-3 border-b border-line bg-sunken shrink-0">
        <button type="button" onClick={() => navigate(PARTNERS_PATH)} className={secondary} aria-label={t('partner.back')}><ArrowLeft size={13} /></button>
        <h1 className="text-sm font-semibold text-ink">{partner?.name ?? ''}</h1>
        {partner && canPost && !editing && (
          <div className="ml-auto flex items-center gap-2">
            <button type="button" onClick={() => navigate(partnerEditPath(id))} className={secondary}><Pencil size={13} /> {t('partner.edit')}</button>
            {!partner.archived_at && (
              <button type="button" onClick={archive} className={secondary}><Archive size={13} /> {t('partner.archive')}</button>
            )}
          </div>
        )}
      </div>
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      {partner && editing && canPost && (
        <div className="p-5 max-w-md">
          <h2 className="text-xs font-semibold text-ink mb-3">{t('form.editTitle')}</h2>
          <PartnerForm initial={{ name: partner.name, joined_on: partner.joined_on, left_on: partner.left_on }} withLeft
            submitLabel={t('form.save')} onCancel={() => navigate(partnerPath(id))}
            onSubmit={async v => { setPartner(await updatePartner(token, id, v)); navigate(partnerPath(id)) }} />
        </div>
      )}
      {partner && !(editing && canPost) && (
        <div className="p-5 space-y-5 max-w-xl text-xs">
          <dl className="grid grid-cols-[10rem_1fr] gap-y-1.5">
            <dt className="text-ink-4">{t('partners.number')}</dt><dd className="tabular-nums">{partner.number}</dd>
            <dt className="text-ink-4">{t('form.joined')}</dt><dd>{partner.joined_on ? formatDate(partner.joined_on) : '—'}</dd>
            <dt className="text-ink-4">{t('form.left')}</dt><dd>{partner.left_on ? formatDate(partner.left_on) : '—'}</dd>
            <dt className="text-ink-4">{t('partners.status')}</dt>
            <dd>{partner.archived_at ? t('partner.archivedOn', { date: formatDate(partner.archived_at.slice(0, 10)) }) : t('partners.active')}</dd>
          </dl>
          <section aria-labelledby="partner-accounts">
            <h2 id="partner-accounts" className="text-xs font-semibold text-ink mb-1.5">{t('partner.accounts')}</h2>
            <dl className="grid grid-cols-[10rem_1fr] gap-y-1.5">
              {([['capital', partner.capital_account_id], ['deposits', partner.deposits_account_id], ['withdrawals', partner.withdrawals_account_id]] as const)
                .map(([k, accountId]) => (
                  <div key={k} className="contents">
                    <dt className="text-ink-4">{t(`partner.${k}`)}</dt>
                    <dd><Link to={`/bookkeeping/accounts/${encodeURIComponent(accountId)}`} className="text-accent hover:underline">{account(accountId)}</Link></dd>
                  </div>
                ))}
            </dl>
          </section>
        </div>
      )}
    </div>
  )
}
