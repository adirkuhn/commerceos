import { appEnv } from '../config/appEnv'
import { codedRequest } from '../settings/codedRequest'
import { fetchPdf } from '../documents/pdf'
import type { Layout, LayoutInput, LayoutKind } from './types'

const base = () => `${appEnv().VITE_API_BASE_URL}/document-layouts`

/** The shop's layouts by type (quote, order, invoice), then name. */
export const listLayouts = (token: string) => codedRequest<Layout[] | null>('GET', base(), token).then(l => l ?? [])
/** The styles a layout starts from; the first is the standard layout. */
export const listPresets = (token: string) => codedRequest<LayoutInput[]>('GET', `${base()}/presets`, token)
/** Adds a layout for a type of document; a type's first layout is its default. */
export const createLayout = (token: string, kind: LayoutKind, name: string, input: LayoutInput) =>
  codedRequest<Layout>('POST', base(), token, { ...input, kind, name })
/** Renames a layout and replaces its content. */
export const updateLayout = (token: string, id: string, name: string, input: LayoutInput) =>
  codedRequest<Layout>('PUT', `${base()}/${id}`, token, { ...input, name })
/** Deletes a layout; a type's default goes only as its last one. */
export const deleteLayout = (token: string, id: string) => codedRequest<null>('DELETE', `${base()}/${id}`, token)
/** Makes a layout its type's default. */
export const makeLayoutDefault = (token: string, id: string) => codedRequest<null>('POST', `${base()}/${id}/default`, token)

/** A sample document of the kind from the shop in the layout as it is being edited. */
export const previewLayout = (token: string, kind: LayoutKind, input: LayoutInput) => fetchPdf(token, `${base()}/preview?kind=${kind}`, input)

/** The sample's first page as a PNG, which every browser shows. */
export const previewLayoutImage = (token: string, kind: LayoutKind, input: LayoutInput) =>
  fetchPdf(token, `${base()}/preview?format=png&kind=${kind}`, input)
