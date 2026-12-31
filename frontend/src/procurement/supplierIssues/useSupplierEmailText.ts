import { useEffect, useRef, useState } from 'react'
import type { SupplierIssueRef, SupplierIssuesEmail } from '../types'
import { issueKey } from './supplierIssueText'

// The supplier email's words for the chosen issues: the shop's Message
// Center template (#409), fetched again whenever the choice changes so
// Copy and Email have it at hand. null while it loads or with nothing
// chosen; failed when the server could not write it.
export function useSupplierEmailText(
  emailText: (issues: SupplierIssueRef[]) => Promise<SupplierIssuesEmail>,
  issues: SupplierIssueRef[],
): { text: SupplierIssuesEmail | null; failed: boolean } {
  const [state, setState] = useState<{ key: string; text: SupplierIssuesEmail | null; failed: boolean }>({ key: '', text: null, failed: false })
  const key = issues.map(issueKey).join(',')
  // The issues of this key: a new array each render, the same choice.
  const latest = useRef(issues)
  latest.current = issues

  useEffect(() => {
    if (key === '') return
    let current = true
    emailText(latest.current.map(i => ({ source: i.source, source_id: i.source_id }))).then(
      text => { if (current) setState({ key, text, failed: false }) },
      () => { if (current) setState({ key, text: null, failed: true }) },
    )
    return () => { current = false }
  }, [emailText, key])

  // A text for an earlier choice is never offered for this one.
  return state.key === key ? { text: state.text, failed: state.failed } : { text: null, failed: false }
}
