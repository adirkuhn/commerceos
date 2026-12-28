import { createHash } from 'node:crypto'
import { readFileSync, readdirSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

// The documentation is plain Markdown in docs/: English at the top,
// Brazilian Portuguese in docs/pt-BR under the same file names. It reads on
// GitHub as it is; these functions turn it into the pages of the website.

const FILES = 'https://github.com/adirkuhn/commerceos/blob/master/'
const PT = 'pt-BR/'
const SOURCE = /<!-- source: (\w+) -->\n?/
const NOTE = '::: info Página em inglês\nEsta página ainda não foi traduzida para o português.\n:::\n\n'

export const docsDir = fileURLToPath(new URL('../docs/', import.meta.url))

/** Every Markdown file under docs/, by its path in it. */
export function readDocs(dir = docsDir) {
  const files = {}
  for (const f of readdirSync(dir, { recursive: true })) {
    if (f.endsWith('.md')) files[f.split(path.sep).join('/')] = readFileSync(path.join(dir, f), 'utf8')
  }
  return files
}

/** What a translation notes about the English page it was made from. */
export const fingerprint = text => createHash('sha256').update(text).digest('hex').slice(0, 12)

/** Whether a translation still matches its English page. */
export function translationState(english, translation) {
  if (translation === undefined) return 'missing'
  const made = translation.match(SOURCE)
  if (!made) return 'unmarked'
  return made[1] === fingerprint(english) ? 'current' : 'outdated'
}

/** GitHub's heading anchors, so a link to a heading works in both places. */
export const slugify = s => s.trim().toLowerCase().replace(/[^\p{L}\p{N}\s_-]/gu, '').replace(/\s/g, '-')

/** Links of the file at `from` (its path in the repository) for the website. */
export function rewriteLinks(text, from) {
  let code = false
  return text.split('\n').map(line => {
    if (/^\s*```/.test(line)) code = !code
    if (code) return line
    return line.replace(/\]\(([^)\s]+)\)/g, (all, target) => {
      if (/^([a-z]+:|#|\/)/i.test(target)) return all
      const [file, hash] = target.split('#')
      const inRepo = path.posix.normalize(path.posix.join(path.posix.dirname(from), file))
      const anchor = hash === undefined ? '' : `#${hash}`
      if (!inRepo.startsWith('docs/')) return `](${FILES}${inRepo}${anchor})`
      return `](${file.replace(/README\.md$/, 'index.md')}${anchor})`
    })
  }).join('\n')
}

/** The website's pages, by path, from the files of docs/. */
export function sitePages(files) {
  const pages = {}
  const add = (to, source, note = '') => {
    const from = `docs/${source}`
    pages[to.replace(/README\.md$/, 'index.md')] = `---\neditPath: ${JSON.stringify(from)}\n---\n\n${note}${rewriteLinks(files[source].replace(SOURCE, ''), from)}`
  }
  for (const f of Object.keys(files)) {
    if (f.startsWith(PT)) {
      if (!(f.slice(PT.length) in files)) throw new Error(`${f} has no English page`)
      continue
    }
    add(f, f)
    if (PT + f in files) add(PT + f, PT + f)
    else add(PT + f, f, NOTE)
  }
  return pages
}
