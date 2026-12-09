export type RateSource = 'manual' | 'ecb'

// What 1 unit of base_currency was worth in currency_code on rate_date,
// in millionths.
export interface ExchangeRate {
  currency_code: string
  base_currency: string
  rate_date: string
  rate_micros: number
  source: RateSource
  updated_at: string
}

export interface CurrentExchangeRates {
  base_currency: string
  date: string
  rates: ExchangeRate[]
}

export interface ExchangeRateSettings {
  ecb_enabled: boolean
  base_currency: string
  last_ecb_date: string | null
}

export interface ExchangeRateSettingsInput {
  ecb_enabled: boolean
}

export interface EcbFetch {
  days: number
  rates: number
  to_date: string | null
}

export interface APIError {
  code: string
  message: string
}

export interface APIResponse<T> {
  data: T | null
  error: APIError | null
}
