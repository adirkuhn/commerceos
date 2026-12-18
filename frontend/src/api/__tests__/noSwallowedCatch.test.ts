import { describe, it, expect } from 'vitest'
import ts from 'typescript'

// No swallowed promise rejections (CLAUDE.md): a failed request must show
// its error (the shared toast, showApiError, or inline), never leave an
// empty screen. This test flags a .catch handler that does nothing -- an
// empty body, or one that only returns undefined. A handler that ignores
// the error on purpose says why in a comment inside its body (the error is
// shown elsewhere, or the call is a best-effort hint).

const SOURCES = Object.fromEntries(
  Object.entries(import.meta.glob<string>(['../../**/*.{ts,tsx}', '!../../**/__tests__/**', '!../../**/*.test.{ts,tsx}', '!../../**/*.d.ts'], { query: '?raw', import: 'default', eager: true }))
    .map(([path, text]) => [path.replace(/^\.\.\/\.\.\//, ''), text]),
)

const doesNothing = (body: ts.ConciseBody): boolean => {
  if (ts.isBlock(body)) return body.statements.length === 0
  if (ts.isIdentifier(body)) return body.text === 'undefined'
  return ts.isVoidExpression(body)
}

/** The swallowing .catch handlers of source, as "line: text". */
export function swallowedCatches(source: string): string[] {
  const file = ts.createSourceFile('x.tsx', source, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX)
  const found: string[] = []
  const visit = (node: ts.Node) => {
    if (ts.isCallExpression(node) && ts.isPropertyAccessExpression(node.expression) && node.expression.name.text === 'catch') {
      const handler = node.arguments[0]
      if (handler && (ts.isArrowFunction(handler) || ts.isFunctionExpression(handler)) && doesNothing(handler.body)) {
        const inside = source.slice(handler.body.getStart(file), handler.body.getEnd())
        if (!/\/\/|\/\*/.test(inside)) {
          found.push(`${file.getLineAndCharacterOfPosition(node.getStart(file)).line + 1}: ${handler.getText(file)}`)
        }
      }
    }
    ts.forEachChild(node, visit)
  }
  visit(file)
  return found
}

describe('no swallowed promise rejections', () => {
  it('in any source file', () => {
    const offenders = Object.entries(SOURCES).flatMap(([path, text]) => swallowedCatches(text).map(s => `${path}:${s}`))
    expect(offenders).toEqual([])
  })
})

describe('swallowedCatches', () => {
  it('finds handlers that do nothing', () => {
    expect(swallowedCatches('load().catch(() => {})\nload().catch(() => undefined)\nload().catch(function () {})\nload().catch(() => void 0)')).toHaveLength(4)
  })

  it('lets through handlers that do something or say why they do not', () => {
    expect(swallowedCatches([
      'load().catch(showApiError)',
      'load().catch(e => setError(apiErrorText(e)))',
      'res.json().catch(() => null)',
      'load().catch(() => { /* the banner is only a hint */ })',
      'load().catch(() => {\n  // shown by SaveStatus\n})',
    ].join('\n'))).toEqual([])
  })
})
