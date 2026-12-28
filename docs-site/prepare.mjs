import { mkdirSync, rmSync, writeFileSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { readDocs, sitePages } from './pages.mjs'

// Writes the website's pages to docs-site/pages (generated, not in git).
const out = fileURLToPath(new URL('./pages/', import.meta.url))
rmSync(out, { recursive: true, force: true })
for (const [file, text] of Object.entries(sitePages(readDocs()))) {
  const to = path.join(out, file)
  mkdirSync(path.dirname(to), { recursive: true })
  writeFileSync(to, text)
}
