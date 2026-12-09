import { useCallback, useRef } from 'react'
import { useAutosave } from '../../documents/useAutosave'
import type { CreateSalesOrderInput } from '../types'
import { createOrderDraft, deleteOrderDraft, updateOrderDraft } from './draftsApi'

// Saves the new-order form as a draft order while it is typed. content
// null means nothing worth keeping yet; baseline is the draft as opened.
// settle() saves what is left and gives the draft's id (for confirming
// it), currentId() the id as it stands, and
// discard() throws it away.
export function useOrderDraftAutosave({ token, draftId, content, baseline, onCreated }: {
  token: string
  draftId: string | null
  content: Partial<CreateSalesOrderInput> | null
  baseline: string | null
  onCreated?: (id: string) => void
}) {
  const id = useRef<string | null>(draftId)
  const autosave = useAutosave({
    value: content,
    baseline,
    save: async c => {
      if (id.current) {
        await updateOrderDraft(token, id.current, c)
        return
      }
      const d = await createOrderDraft(token, c)
      id.current = d.id
      onCreated?.(d.id)
    },
  })

  // Saves what is left first, so the id is the draft's last state.
  const settle = useCallback(async () => {
    await autosave.flush()
    return id.current
  }, [autosave])

  const discard = useCallback(async () => {
    await autosave.cancel()
    if (id.current) await deleteOrderDraft(token, id.current)
    id.current = null
  }, [autosave, token])

  return { status: autosave.status, error: autosave.error, flush: autosave.flush, settle, discard, currentId: () => id.current }
}
