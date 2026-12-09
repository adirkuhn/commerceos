// 2100 basis points -> "21%", 550 -> "5.5%" in the reader's language.
export function formatRate(basisPoints: number, language: string): string {
  return new Intl.NumberFormat(language, { style: 'percent', maximumFractionDigits: 2 }).format(basisPoints / 10000)
}
