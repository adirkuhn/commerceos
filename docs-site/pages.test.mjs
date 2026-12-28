import assert from 'node:assert/strict'
import { test } from 'node:test'
import { fingerprint, rewriteLinks, sitePages, slugify, translationState } from './pages.mjs'

const repo = 'https://github.com/adirkuhn/commerceos/blob/master/'

test('a link inside docs stays as it is', () => {
  assert.equal(rewriteLinks('[a](deploy.md#rolling-back)', 'docs/configuration.md'), '[a](deploy.md#rolling-back)')
})

test('a link out of docs goes to the file on GitHub', () => {
  assert.equal(rewriteLinks('[env](../deploy/prod/.env.example)', 'docs/configuration.md'), `[env](${repo}deploy/prod/.env.example)`)
  assert.equal(rewriteLinks('[env](../../deploy/prod/.env.example)', 'docs/pt-BR/configuration.md'), `[env](${repo}deploy/prod/.env.example)`)
})

test('the README is the index page', () => {
  assert.equal(rewriteLinks('[home](README.md)', 'docs/deploy.md'), '[home](index.md)')
  assert.equal(rewriteLinks('[en](../README.md)', 'docs/pt-BR/README.md'), '[en](../index.md)')
})

test('web links, anchors and code are left alone', () => {
  const md = '[a](https://example.com) [b](#top)\n```\n[c](../x.md)\n```'
  assert.equal(rewriteLinks(md, 'docs/deploy.md'), md)
})

test('anchors are the same as on GitHub', () => {
  assert.equal(slugify('7. Opening balance'), '7-opening-balance')
  assert.equal(slugify('7. Saldo de abertura não lançado'), '7-saldo-de-abertura-não-lançado')
})

test('a translation is current, outdated, unmarked or missing', () => {
  const en = '# Page\n'
  assert.equal(translationState(en, `<!-- source: ${fingerprint(en)} -->\n# Página\n`), 'current')
  assert.equal(translationState('# Page changed\n', `<!-- source: ${fingerprint(en)} -->\n# Página\n`), 'outdated')
  assert.equal(translationState(en, '# Página\n'), 'unmarked')
  assert.equal(translationState(en, undefined), 'missing')
})

test('a page without a translation shows in English with a note', () => {
  const pages = sitePages({ 'README.md': '# Docs\n', 'deploy.md': '# Deploy\n', 'pt-BR/README.md': '# Documentação\n' })
  assert.deepEqual(Object.keys(pages).sort(), ['deploy.md', 'index.md', 'pt-BR/deploy.md', 'pt-BR/index.md'])
  assert.match(pages['pt-BR/deploy.md'], /ainda não foi traduzida/)
  assert.match(pages['pt-BR/deploy.md'], /# Deploy/)
  assert.match(pages['pt-BR/deploy.md'], /editPath: "docs\/deploy.md"/)
  assert.match(pages['pt-BR/index.md'], /editPath: "docs\/pt-BR\/README.md"/)
  assert.doesNotMatch(pages['pt-BR/index.md'], /ainda não foi traduzida/)
})

test('a translation of a page that does not exist is refused', () => {
  assert.throws(() => sitePages({ 'pt-BR/gone.md': '# x\n' }), /pt-BR\/gone\.md has no English page/)
})

test('the source note of a translation is not on its page', () => {
  const pages = sitePages({ 'a.md': '# A\n', 'pt-BR/a.md': '<!-- source: abc123 -->\n# Á\n' })
  assert.doesNotMatch(pages['pt-BR/a.md'], /source:/)
  assert.match(pages['pt-BR/a.md'], /# Á/)
})
