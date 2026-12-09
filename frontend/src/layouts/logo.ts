import type { LayoutLogo } from './types'

export const MAX_LOGO_BYTES = 512 * 1024

/** A picked PNG or JPEG as the API takes it; null with a reason when it can't be one. */
export async function readLogo(file: File): Promise<{ logo: LayoutLogo | null; problem: 'type' | 'size' | null }> {
  if (file.type !== 'image/png' && file.type !== 'image/jpeg') return { logo: null, problem: 'type' }
  if (file.size > MAX_LOGO_BYTES) return { logo: null, problem: 'size' }
  const bytes = new Uint8Array(await file.arrayBuffer())
  let binary = ''
  for (let i = 0; i < bytes.length; i += 0x8000) binary += String.fromCharCode(...bytes.subarray(i, i + 0x8000))
  return { logo: { content_type: file.type, data: btoa(binary) }, problem: null }
}

export const logoSrc = (logo: LayoutLogo) => `data:${logo.content_type};base64,${logo.data}`
