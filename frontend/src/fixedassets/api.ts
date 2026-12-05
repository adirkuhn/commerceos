import { codedRequest } from '../settings/codedRequest'
import { appEnv } from '../config/appEnv'

const api = () => appEnv().VITE_API_BASE_URL

export const ASSET_ROLES = ['fixed_assets', 'accumulated_depreciation', 'depreciation', 'disposal_result'] as const
export type AssetRole = typeof ASSET_ROLES[number]

export interface AssetAccount {
  role: AssetRole
  account_id?: string | null
  code?: string | null
  name?: string | null
}

export interface AssetAccounts {
  ledger: boolean
  complete: boolean
  accounts: AssetAccount[]
}

export interface PurchaseLine {
  document_id: string
  position: number
}

export interface FixedAsset {
  id: string
  name: string
  description: string
  asset_account_id: string
  depreciation_account_id: string
  expense_account_id: string
  purchase_date: string
  cost_minor: number
  residual_minor: number
  life_months: number
  start_month: string
  monthly_minor: number
  purchase_line?: PurchaseLine | null
  disposed_on?: string | null
  proceeds_minor?: number | null
  proceeds_account_id?: string | null
  result_minor?: number | null
  accumulated_minor: number
  book_value_minor: number
  created_at: string
}

export interface ScheduleMonth {
  month: string
  amount_minor: number
  written: boolean
  accumulated_minor: number
  entry_id: string | null
}

export interface FixedAssetDetail extends FixedAsset {
  schedule: ScheduleMonth[]
}

export interface AssetInput {
  name: string
  description: string | null
  asset_account_id: string | null
  depreciation_account_id: string | null
  expense_account_id: string | null
  purchase_date: string
  cost_minor: number
  residual_minor: number | null
  life_months: number
  start_month: string | null
  purchase_line: PurchaseLine | null
}

export interface DisposeInput {
  disposed_on: string
  proceeds_minor?: number
  proceeds_account_id?: string | null
}

export type AssetStatus = 'all' | 'active' | 'disposed'

export function getAssetAccounts(token: string): Promise<AssetAccounts> {
  return codedRequest<AssetAccounts>('GET', `${api()}/fixed-asset-accounts`, token)
}

/** Gives the chart the fixed asset accounts it lacks; picks name existing accounts per role. */
export function setUpAssetAccounts(token: string, picks: Partial<Record<AssetRole, string>>): Promise<AssetAccounts> {
  const body = Object.fromEntries(ASSET_ROLES.map(role => [role, picks[role] ?? null]))
  return codedRequest<AssetAccounts>('PUT', `${api()}/fixed-asset-accounts`, token, body)
}

export function listAssets(token: string, status: AssetStatus = 'all'): Promise<FixedAsset[]> {
  return codedRequest<FixedAsset[]>('GET', `${api()}/fixed-assets?status=${status}`, token)
}

export function getAsset(token: string, id: string): Promise<FixedAssetDetail> {
  return codedRequest<FixedAssetDetail>('GET', `${api()}/fixed-assets/${encodeURIComponent(id)}`, token)
}

export function createAsset(token: string, input: AssetInput): Promise<FixedAssetDetail> {
  return codedRequest<FixedAssetDetail>('POST', `${api()}/fixed-assets`, token, input)
}

export function updateAsset(token: string, id: string, input: AssetInput): Promise<FixedAssetDetail> {
  return codedRequest<FixedAssetDetail>('PUT', `${api()}/fixed-assets/${encodeURIComponent(id)}`, token, input)
}

export async function deleteAsset(token: string, id: string): Promise<void> {
  await codedRequest<null>('DELETE', `${api()}/fixed-assets/${encodeURIComponent(id)}`, token)
}

export function disposeAsset(token: string, id: string, input: DisposeInput): Promise<FixedAssetDetail> {
  return codedRequest<FixedAssetDetail>('POST', `${api()}/fixed-assets/${encodeURIComponent(id)}/dispose`, token, input)
}

export function restoreAsset(token: string, id: string): Promise<FixedAssetDetail> {
  return codedRequest<FixedAssetDetail>('POST', `${api()}/fixed-assets/${encodeURIComponent(id)}/restore`, token)
}
