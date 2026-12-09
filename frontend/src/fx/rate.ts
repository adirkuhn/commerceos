// Exchange rates travel as millionths (rate_micros): 1.0876 is 1 087 600.
// These turn what someone types into that and back, without floating
// point, so 0.1 + 0.2 never becomes a rate.

const MAX_WHOLE_DIGITS = 7

// parseRate reads "1.0876" (a comma works as the point too) as millionths;
// null when it is not a positive rate with at most 6 decimals.
export function parseRate(input: string): number | null {
  const s = input.trim().replace(',', '.')
  const m = /^(\d+)(?:\.(\d{1,6}))?$/.exec(s)
  if (!m || m[1].length > MAX_WHOLE_DIGITS) return null
  const micros = Number(m[1]) * 1_000_000 + Number((m[2] ?? '').padEnd(6, '0') || '0')
  return micros > 0 ? micros : null
}

// formatRate writes millionths as a decimal without trailing zeros.
export function formatRate(micros: number): string {
  const whole = Math.floor(micros / 1_000_000)
  const frac = String(micros % 1_000_000).padStart(6, '0').replace(/0+$/, '')
  return frac ? `${whole}.${frac}` : String(whole)
}
