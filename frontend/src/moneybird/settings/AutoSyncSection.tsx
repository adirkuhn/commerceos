import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { useAuth } from '../../auth/AuthContext'
import { getPostingStatus } from '../../journal/posting'
import { useTranslation } from 'react-i18next'
import { SettingsSection } from '../../shipping/postnl/settingsSectionUi'
import type { MoneybirdSetup } from '../types'
import { useSectionSave, type SaveSettings } from './useSectionSave'

// Warns that sending documents to Moneybird books them a second time when
// the shop also keeps its books here (a chart of accounts is set up).
function LedgerClash() {
  const { t } = useTranslation('journal')
  const { token } = useAuth()
  const [ledger, setLedger] = useState(false)
  useEffect(() => {
    let live = true
    getPostingStatus(token ?? '')
      .then(s => { if (live) setLedger(s.ledger) })
      .catch(() => { /* no books here (Financial off): nothing to warn of */ })
    return () => { live = false }
  }, [token])
  if (!ledger) return null
  return (
    <p role="note" className="rounded-lg bg-warning/10 px-3 py-2 text-2xs text-warning">
      {t('posting.moneybirdSettings')}{' '}<Link to="/bookkeeping" className="underline">{t('posting.moneybirdSettingsLink')}</Link>
    </p>
  )
}

// The auto-sync switch, saved as soon as it's flipped. It flips right away
// and goes back if the save fails.
export function AutoSyncSection({ setup, onSave }: { setup: MoneybirdSetup; onSave: SaveSettings }) {
  const { t } = useTranslation('integrations')
  const [checked, setChecked] = useState(setup.settings.auto_sync)
  const save = useSectionSave(async input => {
    try {
      await onSave(input)
    } catch (err) {
      setChecked(!input.auto_sync)
      throw err
    }
  })
  return (
    <SettingsSection id="mb-auto" title={t('moneybird.auto.title')} body={t('moneybird.auto.body')}>
      <label className="flex items-center gap-2 text-xs text-ink-2">
        <input type="checkbox" checked={checked} disabled={save.saving}
          onChange={e => { setChecked(e.target.checked); void save.run({ auto_sync: e.target.checked }) }} />
        {t('moneybird.auto.label')}
      </label>
      {checked && <LedgerClash />}
      {save.error && <p role="alert" className="text-2xs text-danger">{save.error}</p>}
    </SettingsSection>
  )
}
