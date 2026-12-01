import { appEnv } from '../config/appEnv'
import { codedRequest } from '../settings/codedRequest'
import { fetchPdf } from '../documents/pdf'
import type { Layout, LayoutInput, LayoutKind } from './types'

const base = () => `${appEnv().VITE_API_BASE_URL}/document-layouts`

export const listLayouts = (token: string) => codedRequest<Layout[] | null>('GET', base(), token).then(l => l ?? [])
export const listPresets = (token: string) => codedRequest<LayoutInput[]>('GET', `${base()}/presets`, token)
export const createLayout = (token: string, input: LayoutInput) => codedRequest<Layout>('POST', base(), token, input)
export const updateLayout = (token: string, id: string, input: LayoutInput) => codedRequest<Layout>('PUT', `${base()}/${id}`, token, input)
export const deleteLayout = (token: string, id: string) => codedRequest<null>('DELETE', `${base()}/${id}`, token)
/** Makes the layout the default for exactly these document types. */
export const setLayoutDefaults = (token: string, id: string, kinds: LayoutKind[]) =>
  codedRequest<Layout>('PUT', `${base()}/${id}/defaults`, token, { kinds })

/** A sample invoice from the shop in the layout as it is being edited. */
export const previewLayout = (token: string, input: LayoutInput) => fetchPdf(token, `${base()}/preview`, input)

/** The sample's first page as a PNG, which every browser shows. */
export const previewLayoutImage = (token: string, input: LayoutInput) => fetchPdf(token, `${base()}/preview?format=png`, input)
