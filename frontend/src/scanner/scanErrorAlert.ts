import { useEffect, useRef, type RefObject } from 'react'
import { playErrorSound } from './errorSound'

// A barcode scanner types its code fast and ends with Return: keys closer
// together than this belong to one scan.
const SCAN_KEY_GAP_MS = 300

// While a scan error alert is open, every scan made without confirming it
// beeps again, once per scan: the scan box is disabled, so the scan would
// otherwise be lost without a sound. Escape, Tab and Return or Space on the
// alert's own button are the user confirming it, not a scan.
export function useBeepOnScanWhileOpen() {
  useEffect(() => {
    let last = -Infinity
    function onKeyDown(e: KeyboardEvent) {
      const scanKey = e.key.length === 1 || e.key === 'Enter'
      if (!scanKey || e.ctrlKey || e.metaKey || e.altKey) return
      if (e.target instanceof HTMLElement && e.target.closest('button, a[href]')) return
      const now = Date.now()
      if (now - last > SCAN_KEY_GAP_MS) playErrorSound()
      last = now
    }
    document.addEventListener('keydown', onKeyDown, true)
    return () => document.removeEventListener('keydown', onKeyDown, true)
  }, [])
}

// Once the scan error alert is confirmed, the cursor goes back to the scan
// box with the failed code selected, so the next scan replaces it. It waits
// for the alert to close: the scan box is disabled until then.
export function useFocusScanInputAfterAlert(inputRef: RefObject<HTMLInputElement>, alertOpen: boolean) {
  const wasOpen = useRef(alertOpen)
  useEffect(() => {
    if (wasOpen.current && !alertOpen) {
      inputRef.current?.focus()
      inputRef.current?.select()
    }
    wasOpen.current = alertOpen
  }, [alertOpen, inputRef])
}
