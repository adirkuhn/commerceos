import { fingerprint, readDocs, translationState } from './pages.mjs'

// Lists the pt-BR pages that are missing or were made from an older English
// page. It only warns: English may be ahead of the translation.
const files = readDocs()
const warn = process.env.GITHUB_ACTIONS ? '::warning::' : ''
for (const f of Object.keys(files).filter(f => !f.startsWith('pt-BR/')).sort()) {
  const state = translationState(files[f], files[`pt-BR/${f}`])
  if (state === 'current') continue
  console.log(`${warn}docs/pt-BR/${f}: ${state}${state === 'missing' ? '' : `, current source is ${fingerprint(files[f])}`}`)
}
