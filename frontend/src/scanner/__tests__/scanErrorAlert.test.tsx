// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { act, fireEvent, render, screen } from '@testing-library/react'
import { useRef, useState } from 'react'
import { useBeepOnScanWhileOpen, useFocusScanInputAfterAlert } from '../scanErrorAlert'
import { Dialog } from '../../components/common/Dialog'

vi.mock('../errorSound', () => ({ playErrorSound: vi.fn() }))
import { playErrorSound } from '../errorSound'

function Alert({ onDismiss }: { onDismiss: () => void }) {
  useBeepOnScanWhileOpen()
  return (
    <Dialog onClose={onDismiss} label="Scan error" initialFocus="dialog">
      <button type="button" onClick={onDismiss}>OK</button>
    </Dialog>
  )
}

// The scan box as the scan screens have it: disabled while the alert is
// open, the failed code kept in it.
function ScanBox() {
  const ref = useRef<HTMLInputElement>(null)
  const [alert, setAlert] = useState(false)
  const [code, setCode] = useState('')
  useFocusScanInputAfterAlert(ref, alert)
  return (
    <>
      <input aria-label="code" ref={ref} value={code} onChange={e => setCode(e.target.value)} disabled={alert} />
      <button type="button" onClick={() => { setCode('8712345678906'); setAlert(true) }}>mis-scan</button>
      {alert && <Alert onDismiss={() => setAlert(false)} />}
    </>
  )
}

function scan(target: Element, code: string) {
  for (const key of code) fireEvent.keyDown(target, { key })
  fireEvent.keyDown(target, { key: 'Enter' })
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.useFakeTimers()
})
afterEach(() => vi.useRealTimers())

describe('scan error alert', () => {
  it('beeps once for each scan made while the alert is open', () => {
    render(<ScanBox />)
    fireEvent.click(screen.getByText('mis-scan'))
    const dialog = screen.getByRole('dialog')

    scan(dialog, '123456')
    expect(playErrorSound).toHaveBeenCalledTimes(1)

    act(() => { vi.advanceTimersByTime(1000) })
    scan(dialog, '654321')
    expect(playErrorSound).toHaveBeenCalledTimes(2)
  })

  it('does not beep when the alert is confirmed with the keyboard', () => {
    render(<ScanBox />)
    fireEvent.click(screen.getByText('mis-scan'))
    const ok = screen.getByText('OK')
    ok.focus()
    fireEvent.keyDown(ok, { key: 'Enter' })
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
    expect(playErrorSound).not.toHaveBeenCalled()
  })

  it('does not beep once the alert is closed', () => {
    render(<ScanBox />)
    fireEvent.click(screen.getByText('mis-scan'))
    fireEvent.click(screen.getByText('OK'))
    scan(screen.getByLabelText('code'), '123456')
    expect(playErrorSound).not.toHaveBeenCalled()
  })

  it('after confirming, puts the cursor back in the scan box with the code selected', () => {
    render(<ScanBox />)
    fireEvent.click(screen.getByText('mis-scan'))
    fireEvent.click(screen.getByText('OK'))

    const input = screen.getByLabelText<HTMLInputElement>('code')
    expect(document.activeElement).toBe(input)
    expect(input.selectionStart).toBe(0)
    expect(input.selectionEnd).toBe('8712345678906'.length)
  })
})
