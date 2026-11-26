import type { ReactNode } from 'react'

// Lower case without accents, char by char, so "acai" finds "Açaí".
function fold(c: string): string {
  return c.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()
}

// The [start, end) ranges of text the words match, merged and in order.
export function matchRanges(text: string, words: readonly string[]): [number, number][] {
  let folded = ''
  const origin: number[] = []
  for (let i = 0; i < text.length; i++) {
    const f = fold(text[i])
    for (let j = 0; j < f.length; j++) origin.push(i)
    folded += f
  }
  origin.push(text.length)
  const ranges: [number, number][] = []
  for (const w of words.map(fold).filter(Boolean)) {
    for (let at = folded.indexOf(w); at !== -1; at = folded.indexOf(w, at + w.length)) {
      ranges.push([origin[at], origin[at + w.length - 1] + 1])
    }
  }
  ranges.sort((a, b) => a[0] - b[0])
  const merged: [number, number][] = []
  for (const r of ranges) {
    const last = merged[merged.length - 1]
    if (last && r[0] <= last[1]) last[1] = Math.max(last[1], r[1])
    else merged.push([r[0], r[1]])
  }
  return merged
}

// The words typed in a query.
export function queryWords(query: string): string[] {
  return query.trim().split(/\s+/).filter(Boolean)
}

// Text with the parts the words match in <mark>.
export function Highlighted({ text, words }: { text: string; words: readonly string[] }) {
  const parts: ReactNode[] = []
  let at = 0
  for (const [start, end] of matchRanges(text, words)) {
    if (start > at) parts.push(text.slice(at, start))
    parts.push(<mark key={start} className="bg-transparent text-ink font-semibold">{text.slice(start, end)}</mark>)
    at = end
  }
  if (at < text.length) parts.push(text.slice(at))
  return <>{parts}</>
}
