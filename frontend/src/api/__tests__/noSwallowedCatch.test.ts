import { describe, it, expect } from 'vitest'
import ts from 'typescript'

// No swallowed promise rejections (CLAUDE.md): a failed request must show
// its error (the shared toast, showApiError, or inline), never leave an
// empty screen. This test flags a .catch handler that does nothing -- an
// empty body, one that only returns undefined, or one that only returns a
// fallback literal (`.catch(() => [])`, `.catch(() => null)`), which makes a
// failed read look like an empty or "no" answer. A handler that ignores
// the error on purpose says why in a comment inside its body (the error is
// shown elsewhere, or the call is a best-effort hint). Reading a response
// body (`res.json().catch(() => null)`) is not a request and may fall back.

const SOURCES = Object.fromEntries(
  Object.entries(import.meta.glob<string>(['../../**/*.{ts,tsx}', '!../../**/__tests__/**', '!../../**/*.test.{ts,tsx}', '!../../**/*.d.ts'], { query: '?raw', import: 'default', eager: true }))
    .map(([path, text]) => [path.replace(/^\.\.\/\.\.\//, ''), text]),
)

const unwrap = (e: ts.Expression): ts.Expression =>
  ts.isParenthesizedExpression(e) || ts.isAsExpression(e) || ts.isSatisfiesExpression(e) ? unwrap(e.expression) : e

const isLiteral = (e: ts.Expression): boolean => {
  const x = unwrap(e)
  switch (x.kind) {
    case ts.SyntaxKind.NullKeyword:
    case ts.SyntaxKind.TrueKeyword:
    case ts.SyntaxKind.FalseKeyword:
    case ts.SyntaxKind.NumericLiteral:
    case ts.SyntaxKind.StringLiteral:
    case ts.SyntaxKind.NoSubstitutionTemplateLiteral:
    case ts.SyntaxKind.ArrayLiteralExpression:
    case ts.SyntaxKind.ObjectLiteralExpression:
      return true
  }
  return ts.isPrefixUnaryExpression(x) && ts.isNumericLiteral(x.operand)
}

const doesNothing = (body: ts.ConciseBody): boolean => {
  if (ts.isBlock(body)) {
    if (body.statements.length === 0) return true
    const [only] = body.statements
    return body.statements.length === 1 && ts.isReturnStatement(only) && (!only.expression || doesNothing(only.expression))
  }
  if (ts.isIdentifier(body)) return body.text === 'undefined'
  return ts.isVoidExpression(body) || isLiteral(body)
}

// readsBody: the promise caught is a response body read (res.json(),
// res.text()), not a request.
const readsBody = (caught: ts.Expression): boolean =>
  ts.isCallExpression(caught) && ts.isPropertyAccessExpression(caught.expression) &&
  ['json', 'text'].includes(caught.expression.name.text)

/** The swallowing .catch handlers of source, as "line: text". */
export function swallowedCatches(source: string): string[] {
  const file = ts.createSourceFile('x.tsx', source, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX)
  const found: string[] = []
  const visit = (node: ts.Node) => {
    if (ts.isCallExpression(node) && ts.isPropertyAccessExpression(node.expression) && node.expression.name.text === 'catch') {
      const handler = node.arguments[0]
      if (handler && (ts.isArrowFunction(handler) || ts.isFunctionExpression(handler)) && doesNothing(handler.body) &&
        !readsBody(node.expression.expression)) {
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

  it('finds handlers that fall back to a literal, hiding the error (#210)', () => {
    expect(swallowedCatches([
      'listAIConnections(token).catch(() => [])',
      'getPeriodLock(token).catch(() => null)',
      'getCustomer(token, id).catch(e => null)',
      'load().catch(() => ({}))',
      'load().catch(() => false)',
      'load().catch(() => 0)',
      "load().catch(() => '')",
      'load().catch(() => [] as Row[])',
      'load().catch(() => { return null })',
      'load().catch(function () { return [] })',
    ].join('\n'))).toHaveLength(10)
  })

  it('lets through handlers that do something or say why they do not', () => {
    expect(swallowedCatches([
      'load().catch(showApiError)',
      'load().catch(e => setError(apiErrorText(e)))',
      'res.json().catch(() => null)',
      'await res.text().catch(() => "")',
      'load().catch(e => { showApiError(e); return null })',
      'load().catch(() => { /* the banner is only a hint */ })',
      'load().catch(() => {\n  // shown by SaveStatus\n})',
    ].join('\n'))).toEqual([])
  })
})
