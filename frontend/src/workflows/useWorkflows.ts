import { useEffect, useState } from 'react'
import { listWorkflows } from './api'
import type { Workflow } from './types'

/** The shop's workflows, for a picker; [] when they cannot be read. */
export function useWorkflows(token: string): Workflow[] {
  const [list, setList] = useState<Workflow[]>([])
  useEffect(() => {
    let live = true
    listWorkflows(token).then(l => { if (live) setList(l) }).catch(() => {})
    return () => { live = false }
  }, [token])
  return list
}
