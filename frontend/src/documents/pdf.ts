import { CodedApiError } from '../api/codedApiError'
import { appEnv } from '../config/appEnv'

// A document's files from the API (GET .../pdf, .../ubl, or POST for a
// preview), opening and saving them. The API names each file ("Acme BV -
// 2026-3153.pdf") in Content-Disposition; the file keeps that name. An
// error answers with the usual JSON envelope.

// Where a file fetched with GET came from, so a tab can open it by a link
// named after it (openPdf).
const sources = new WeakMap<Blob, { token: string; path: string }>()

/** The file name a Content-Disposition header gives: the UTF-8 one (filename*), else the ASCII one, else fallback. */
export function fileNameOf(disposition: string | null, fallback: string): string {
  if (!disposition) return fallback
  const utf8 = /filename\*\s*=\s*UTF-8''([^;]+)/i.exec(disposition)?.[1]
  if (utf8) {
    try {
      return decodeURIComponent(utf8.trim())
    } catch {
      // A broken encoding: the ASCII name below.
    }
  }
  const plain = /filename\s*=\s*(?:"((?:[^"\\]|\\.)*)"|([^;\s]+))/i.exec(disposition)
  const name = plain?.[1]?.replace(/\\(.)/g, '$1') ?? plain?.[2]
  return name || fallback
}

/** The file at url, named as the API names it. */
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
  const blob = await res.blob()
  const file = new File([blob], fileNameOf(res.headers.get('Content-Disposition'), 'document'), { type: blob.type })
  const api = appEnv().VITE_API_BASE_URL
  if (body === undefined && url.startsWith(`${api}/`)) sources.set(file, { token, path: url.slice(api.length) })
  return file
}

/**
 * A short-lived address of the API's file at path (under the API base) that
 * a tab opens without the Authorization header, its last segment name, so
 * the browser saves the file under that name.
 */
export async function fileLink(token: string, path: string, name: string): Promise<string> {
  const api = appEnv().VITE_API_BASE_URL
  const res = await fetch(`${api}/file-links`, {
    method: 'POST',
    headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
    body: JSON.stringify({ path, name }),
  })
  const envelope = await res.json().catch(() => null)
  if (!res.ok || !envelope?.data?.path) throw CodedApiError.fromEnvelope(envelope?.error ?? null, res.status)
  return `${api}${envelope.data.path}`
}

// The address a tab opens the file at: a link named after it, else (a
// preview, or no link to be had) the file itself, which a blob: URL
// cannot name.
async function addressOf(blob: Blob): Promise<string> {
  const source = sources.get(blob)
  if (source && blob instanceof File) {
    try {
      return await fileLink(source.token, source.path, blob.name)
    } catch {
      // The file itself, below.
    }
  }
  return URL.createObjectURL(blob)
}

/** Opens the PDF in a new tab, under its name; the tab is opened first so a pop-up blocker lets it through. */
export async function openPdf(load: () => Promise<Blob>): Promise<void> {
  const tab = window.open('', '_blank')
  try {
    const url = await addressOf(await load())
    if (tab) tab.location.href = url
    else window.location.assign(url)
  } catch (e) {
    tab?.close()
    throw e
  }
}

/**
 * Opens the API's file at path (under the API base) in a new tab by a file
 * link named name, without fetching the file here; the tab is opened first
 * so a pop-up blocker lets it through.
 */
export async function openFileLink(token: string, path: string, name: string): Promise<void> {
  const tab = window.open('', '_blank')
  try {
    const url = await fileLink(token, path, name)
    if (tab) tab.location.href = url
    else window.location.assign(url)
  } catch (e) {
    tab?.close()
    throw e
  }
}

/** Saves a file the browser downloads under name, by default the name the API gave it. */
export async function saveFile(load: () => Promise<Blob>, name?: string): Promise<void> {
  const blob = await load()
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = name ?? (blob instanceof File && blob.name ? blob.name : 'download')
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 0)
}
