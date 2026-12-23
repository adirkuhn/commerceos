// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { fetchPdf, fileNameOf, openFileLink, openPdf, saveFile } from '../pdf'

const API = 'https://api.commerceos.dev.localhost/api/v1'
const ID = '0b7a3a8e-3b0e-4f7e-9d43-1c1f8f6f0a11'
const DISPOSITION = `inline; filename="Cafe Ze - 2026-3153.pdf"; filename*=UTF-8''Caf%C3%A9%20Z%C3%A9%20-%202026-3153.pdf`

function pdfResponse(disposition = DISPOSITION) {
  return new Response(new Blob(['%PDF']), { status: 200, headers: { 'Content-Type': 'application/pdf', 'Content-Disposition': disposition } })
}

function json(status: number, body: unknown) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

function fakeTab() {
  return { location: { href: '' }, close: vi.fn() }
}

beforeEach(() => {
  URL.createObjectURL = vi.fn(() => 'blob:3f1c-random-key')
  URL.revokeObjectURL = vi.fn()
})

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('fileNameOf', () => {
  it('reads the UTF-8 name first, then the ASCII one', () => {
    expect(fileNameOf(DISPOSITION, 'x.pdf')).toBe('Café Zé - 2026-3153.pdf')
    expect(fileNameOf('attachment; filename="Acme BV - 2026-3153.xml"', 'x.xml')).toBe('Acme BV - 2026-3153.xml')
    expect(fileNameOf('attachment; filename=invoices.zip', 'x.zip')).toBe('invoices.zip')
    expect(fileNameOf(null, 'x.pdf')).toBe('x.pdf')
    expect(fileNameOf("inline; filename*=UTF-8''%E0%A4%A", 'x.pdf')).toBe('x.pdf')
  })
})

describe('fetchPdf', () => {
  it('is a file named as the API names it', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => pdfResponse()))
    const file = await fetchPdf('tok', `${API}/invoices/${ID}/pdf`)
    expect(file).toBeInstanceOf(File)
    expect((file as File).name).toBe('Café Zé - 2026-3153.pdf')
  })
})

describe('openPdf', () => {
  it('opens the file by a link named after it, not by a blob: URL', async () => {
    const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
      if (url.endsWith('/file-links')) {
        expect(init?.method).toBe('POST')
        expect(init?.headers).toMatchObject({ Authorization: 'Bearer tok' })
        expect(JSON.parse(String(init?.body))).toEqual({ path: `/invoices/${ID}/pdf`, name: 'Café Zé - 2026-3153.pdf' })
        return json(201, { data: { path: '/file-links/t.i.cket/Caf%C3%A9%20Z%C3%A9%20-%202026-3153.pdf', expires_at: '2026-12-21T10:02:00Z' } })
      }
      return pdfResponse()
    })
    vi.stubGlobal('fetch', fetchMock)
    const tab = fakeTab()
    vi.spyOn(window, 'open').mockReturnValue(tab as never)

    await openPdf(() => fetchPdf('tok', `${API}/invoices/${ID}/pdf`))

    expect(tab.location.href).toBe(`${API}/file-links/t.i.cket/Caf%C3%A9%20Z%C3%A9%20-%202026-3153.pdf`)
    expect(URL.createObjectURL).not.toHaveBeenCalled()
  })

  it('falls back to the file itself when no link can be made', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => url.endsWith('/file-links') ? json(500, { data: null, error: { code: 'INTERNAL_ERROR', message: 'x' } }) : pdfResponse()))
    const tab = fakeTab()
    vi.spyOn(window, 'open').mockReturnValue(tab as never)

    await openPdf(() => fetchPdf('tok', `${API}/invoices/${ID}/pdf`))

    expect(tab.location.href).toBe('blob:3f1c-random-key')
    const opened = vi.mocked(URL.createObjectURL).mock.calls[0][0] as File
    expect(opened.name).toBe('Café Zé - 2026-3153.pdf')
  })

  it('closes the tab and throws the API error when the file cannot be made', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => json(409, { data: null, error: { code: 'INVOICE_NOT_ISSUED', message: 'not issued' } })))
    const tab = fakeTab()
    vi.spyOn(window, 'open').mockReturnValue(tab as never)

    await expect(openPdf(() => fetchPdf('tok', `${API}/invoices/${ID}/ubl`))).rejects.toMatchObject({ code: 'INVOICE_NOT_ISSUED' })
    expect(tab.close).toHaveBeenCalled()
  })
})

describe('openFileLink', () => {
  it('opens the file at path in a new tab by a link, without fetching the file', async () => {
    const fetchMock = vi.fn(async (_url: string, init?: RequestInit) => {
      expect(JSON.parse(String(init?.body))).toEqual({ path: `/procurement/purchase-order-documents/${ID}/file`, name: 'order.pdf' })
      return json(201, { data: { path: '/file-links/t.i.cket/order.pdf', expires_at: '2026-12-21T10:02:00Z' } })
    })
    vi.stubGlobal('fetch', fetchMock)
    const tab = fakeTab()
    vi.spyOn(window, 'open').mockReturnValue(tab as never)

    await openFileLink('tok', `/procurement/purchase-order-documents/${ID}/file`, 'order.pdf')

    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(fetchMock.mock.calls[0][0]).toBe(`${API}/file-links`)
    expect(tab.location.href).toBe(`${API}/file-links/t.i.cket/order.pdf`)
  })

  it('closes the tab and throws the API error when no link can be made', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => json(422, { data: null, error: { code: 'FILE_LINK_PATH_NOT_ALLOWED', message: 'no' } })))
    const tab = fakeTab()
    vi.spyOn(window, 'open').mockReturnValue(tab as never)

    await expect(openFileLink('tok', '/x', 'a.pdf')).rejects.toMatchObject({ code: 'FILE_LINK_PATH_NOT_ALLOWED' })
    expect(tab.close).toHaveBeenCalled()
  })
})

describe('saveFile', () => {
  it('saves under the name from Content-Disposition', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => pdfResponse(`attachment; filename="Acme BV - 2026-3153.xml"; filename*=UTF-8''Acme%20BV%20-%202026-3153.xml`)))
    let saved = ''
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) { saved = this.download })

    await saveFile(() => fetchPdf('tok', `${API}/invoices/${ID}/ubl`))

    expect(saved).toBe('Acme BV - 2026-3153.xml')
  })
})
