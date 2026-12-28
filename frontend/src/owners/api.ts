import { codedRequest } from '../settings/codedRequest'
import { appEnv } from '../config/appEnv'
import type { Correction, IncomeTax, LegalForm, LegalFormState, Partner, PartnerFacts, PartnerInput, ProfitSplit, Share, TaxParamsInput } from './types'

const api = () => appEnv().VITE_API_BASE_URL
const partner = (id: string) => `${api()}/partners/${encodeURIComponent(id)}`

export function getLegalForm(token: string): Promise<LegalFormState> {
  return codedRequest<LegalFormState>('GET', `${api()}/legal-form`, token)
}

export function setLegalForm(token: string, legalForm: LegalForm): Promise<LegalFormState> {
  return codedRequest<LegalFormState>('PUT', `${api()}/legal-form`, token, { legal_form: legalForm })
}

export function listPartners(token: string): Promise<Partner[]> {
  return codedRequest<Partner[]>('GET', `${api()}/partners`, token)
}

export function getPartner(token: string, id: string): Promise<Partner> {
  return codedRequest<Partner>('GET', partner(id), token)
}

export function createPartner(token: string, input: { name: string; joined_on: string | null }): Promise<Partner> {
  return codedRequest<Partner>('POST', `${api()}/partners`, token, input)
}

export function updatePartner(token: string, id: string, input: PartnerInput): Promise<Partner> {
  return codedRequest<Partner>('PUT', partner(id), token, input)
}

export function archivePartner(token: string, id: string): Promise<Partner> {
  return codedRequest<Partner>('POST', `${partner(id)}/archive`, token)
}

export function getProfitSplit(token: string, yearId: string): Promise<ProfitSplit> {
  return codedRequest<ProfitSplit>('GET', `${api()}/financial-years/${encodeURIComponent(yearId)}/profit-split`, token)
}

export function setProfitSplit(token: string, yearId: string, shares: Share[]): Promise<ProfitSplit> {
  return codedRequest<ProfitSplit>('PUT', `${api()}/financial-years/${encodeURIComponent(yearId)}/profit-split`, token, { shares })
}

const incomeTax = (yearId: string) => `${api()}/financial-years/${encodeURIComponent(yearId)}/income-tax`

export function getIncomeTax(token: string, yearId: string): Promise<IncomeTax> {
  return codedRequest<IncomeTax>('GET', incomeTax(yearId), token)
}

export function setIncomeTaxCorrections(token: string, yearId: string, partnerId: string, corrections: Correction[]): Promise<IncomeTax> {
  return codedRequest<IncomeTax>('PUT', `${incomeTax(yearId)}/partners/${encodeURIComponent(partnerId)}/corrections`, token, { corrections })
}

/** Sets a year's own tax figures; null goes back to the app's. */
export function setIncomeTaxParams(token: string, yearId: string, params: TaxParamsInput | null): Promise<IncomeTax> {
  return codedRequest<IncomeTax>('PUT', `${incomeTax(yearId)}/params`, token, { params })
}

/** Sets which assets bought in the year are left out of its KIA. */
export function setIncomeTaxKIA(token: string, yearId: string, excludedAssetIds: string[]): Promise<IncomeTax> {
  return codedRequest<IncomeTax>('PUT', `${incomeTax(yearId)}/kia`, token, { excluded_asset_ids: excludedAssetIds })
}

/** Sets what a partner says about their year. */
export function setIncomeTaxFacts(token: string, yearId: string, partnerId: string, facts: PartnerFacts): Promise<IncomeTax> {
  return codedRequest<IncomeTax>('PUT', `${incomeTax(yearId)}/partners/${encodeURIComponent(partnerId)}/facts`, token, facts)
}
