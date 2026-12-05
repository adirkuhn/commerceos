import { appEnv } from '../config/appEnv'
import { codedRequest } from '../settings/codedRequest'
import type { CustomField, CustomFieldCreate, CustomFieldEntity, CustomFieldInput, CustomFieldValue } from './types'

const base = () => `${appEnv().VITE_API_BASE_URL}/custom-fields`
const values = () => `${appEnv().VITE_API_BASE_URL}/custom-field-values`

/** The shop's fields in their order, archived ones too; one kind of record or all. */
export const listCustomFields = (token: string, entity?: CustomFieldEntity) =>
  codedRequest<CustomField[] | null>('GET', entity ? `${base()}?entity=${entity}` : base(), token).then(l => l ?? [])
export const createCustomField = (token: string, input: CustomFieldCreate) =>
  codedRequest<CustomField>('POST', base(), token, input)
export const updateCustomField = (token: string, id: string, input: CustomFieldInput) =>
  codedRequest<CustomField>('PUT', `${base()}/${encodeURIComponent(id)}`, token, input)
export const archiveCustomField = (token: string, id: string) =>
  codedRequest<CustomField>('POST', `${base()}/${encodeURIComponent(id)}/archive`, token)
export const restoreCustomField = (token: string, id: string) =>
  codedRequest<CustomField>('POST', `${base()}/${encodeURIComponent(id)}/restore`, token)
/** Puts every field of one kind of record (archived ones too) in the order of ids. */
export const reorderCustomFields = (token: string, entity: CustomFieldEntity, ids: string[]) =>
  codedRequest<CustomField[] | null>('PUT', `${base()}/order`, token, { entity, ids }).then(l => l ?? [])

/** What one record filled in. */
export const getCustomFieldValues = (token: string, entity: CustomFieldEntity, id: string) =>
  codedRequest<CustomFieldValue[] | null>('GET', `${values()}/${entity}/${encodeURIComponent(id)}`, token).then(l => l ?? [])
/** Changes some values (field id → text; "" clears one); others stay. */
export const setCustomFieldValues = (token: string, entity: CustomFieldEntity, id: string, changed: Record<string, string>) =>
  codedRequest<CustomFieldValue[] | null>('PUT', `${values()}/${entity}/${encodeURIComponent(id)}`, token, { values: changed }).then(l => l ?? [])
