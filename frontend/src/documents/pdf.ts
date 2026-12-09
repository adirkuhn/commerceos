import { CodedApiError } from '../api/codedApiError'

// A document's PDF from the API (GET .../pdf, or POST for a preview), and
// opening it. An error answers with the usual JSON envelope.
export async function fetchPdf(token: string, url: string, body?: unknown): Promise<Blob> {
  const res = await fetch(url, {
    method: body === undefined ? 'GET' : 'POST',
    headers: { Authorization: `Bearer ${token}`, ...(body === undefined ? {} : { 'Content-Type': 'application/json' }) },
    ...(body === undefined ? {} : { body: JSON.stringify(body) }),
  })
  if (!res.ok) {
    const envelope = await res.json().catch(() => null)
    throw CodedApiError.fromEnvelope(envelope?.error ?? null, res.status)
  }
  return res.blob()
}

/** Opens the PDF in a new tab; the tab is opened first so a pop-up blocker lets it through. */
export async function openPdf(load: () => Promise<Blob>): Promise<void> {
  const tab = window.open('', '_blank')
  try {
    const url = URL.createObjectURL(await load())
    if (tab) tab.location.href = url
    else window.location.assign(url)
  } catch (e) {
    tab?.close()
    throw e
  }
}

/** Saves a file the browser downloads under name. */
export async function saveFile(load: () => Promise<Blob>, name: string): Promise<void> {
  const url = URL.createObjectURL(await load())
  const a = document.createElement('a')
  a.href = url
  a.download = name
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 0)
}
