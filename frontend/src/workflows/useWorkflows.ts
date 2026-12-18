import { useEffect, useState } from 'react'
import { listWorkflows } from './api'
import type { Workflow } from './types'
import { showApiError } from '../components/common/errorToast'

/** The shop's workflows, for a picker; [] when they cannot be read. */
export function useWorkflows(token: string): Workflow[] {
  const [list, setList] = useState<Workflow[]>([])
  useEffect(() => {
    let live = true
    listWorkflows(token).then(l => { if (live) setList(l) }).catch(showApiError)
    return () => { live = false }
  }, [token])
  return list
}
