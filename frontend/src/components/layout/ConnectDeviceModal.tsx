import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { X } from 'lucide-react'
import clsx from 'clsx'
import { Dialog } from '../common/Dialog'
import { MobileConnectCard } from '../../devices/MobileConnectCard'
import { ScannerPairingPanel } from '../../scanner/ScannerPairingPanel'

type ConnectTab = 'app' | 'scanner'

const TABS: ConnectTab[] = ['app', 'scanner']

// ConnectDeviceModal: the top bar's QR button. Two separate ways in, each
// with its own QR code:
//   - "CommerceOS app" (default): the commerceos://connect link with the
//     server address only. It never carries a sign-in or pairing token.
//   - "Web scanner": the one-time pairing code for the browser scanner.
// The pairing code is asked for only once the Web scanner tab is opened, so
// opening the dialog for the app doesn't create an unused code. After that
// the panel stays mounted (hidden), so switching tabs keeps the same code.
export function ConnectDeviceModal({ token, onClose }: { token: string; onClose: () => void }) {
  const { t } = useTranslation(['layout', 'common'])
  const [tab, setTab] = useState<ConnectTab>('app')
  const [scannerOpened, setScannerOpened] = useState(false)
  const label = { app: t('connectDevice.appTab'), scanner: t('connectDevice.scannerTab') }

  const select = (next: ConnectTab) => {
    setTab(next)
    if (next === 'scanner') setScannerOpened(true)
  }

  return (
    <Dialog onClose={onClose} className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4">
      <div className="w-full max-w-md rounded-xl bg-surface border border-line shadow-xl">
        <div className="flex items-center justify-between px-5 py-4 border-b border-line">
          <h2 className="text-sm font-semibold text-ink">{t('connectDevice.title')}</h2>
          <button aria-label={t('common:actions.close')} type="button" onClick={onClose} title={t('common:actions.close')}>
            <X size={16} className="text-ink-4" />
          </button>
        </div>

        <div role="tablist" className="flex gap-1 px-5 pt-3">
          {TABS.map(id => (
            <button key={id} id={`connect-tab-${id}`} role="tab" type="button"
              aria-selected={tab === id} aria-controls={`connect-panel-${id}`}
              onClick={() => select(id)}
              className={clsx('px-2.5 py-1 rounded-md text-xs', tab === id ? 'bg-accent/10 text-accent font-medium' : 'text-ink-3 hover:bg-hover')}>
              {label[id]}
            </button>
          ))}
        </div>

        <div id="connect-panel-app" role="tabpanel" aria-labelledby="connect-tab-app" hidden={tab !== 'app'}>
          {tab === 'app' && <MobileConnectCard className="p-5" />}
        </div>
        <div id="connect-panel-scanner" role="tabpanel" aria-labelledby="connect-tab-scanner" hidden={tab !== 'scanner'}>
          {scannerOpened && <ScannerPairingPanel token={token} />}
        </div>
      </div>
    </Dialog>
  )
}
