import { appEnv } from '../config/appEnv'
import { codedRequest } from '../settings/codedRequest'
import { fetchPdf } from '../documents/pdf'
import type { Layout, LayoutInput, LayoutKind } from './types'

const base = () => `${appEnv().VITE_API_BASE_URL}/document-layouts`

/** The shop's own layouts, one per type it has laid out. */
export const listLayouts = (token: string) => codedRequest<Layout[] | null>('GET', base(), token).then(l => l ?? [])
/** The styles a layout starts from; the first is the standard layout. */
export const listPresets = (token: string) => codedRequest<LayoutInput[]>('GET', `${base()}/presets`, token)
/** Lays out a type of document, or saves over its layout. */
export const saveLayout = (token: string, kind: LayoutKind, input: LayoutInput) => codedRequest<Layout>('PUT', `${base()}/${kind}`, token, input)
/** Drops a type's layout: its documents print in the standard layout again. */
export const resetLayout = (token: string, kind: LayoutKind) => codedRequest<null>('DELETE', `${base()}/${kind}`, token)

/** A sample document of the kind from the shop in the layout as it is being edited. */
export const previewLayout = (token: string, kind: LayoutKind, input: LayoutInput) => fetchPdf(token, `${base()}/preview?kind=${kind}`, input)

/** The sample's first page as a PNG, which every browser shows. */
export const previewLayoutImage = (token: string, kind: LayoutKind, input: LayoutInput) =>
  fetchPdf(token, `${base()}/preview?format=png&kind=${kind}`, input)
