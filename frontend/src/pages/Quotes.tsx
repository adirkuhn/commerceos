import { useEffect, useState } from 'react'
import { useAuth } from '../auth/AuthContext'
import { NEW_RECORD, useRoutedEditor } from '../routing/useRoutedEditor'
import { useStackNavigation } from '../routing/useStackNavigation'
import { QuoteEditor } from '../quotes/QuoteEditor'
import { SavedQuotesList } from '../quotes/SavedQuotesList'

// Quotes: the saved list at /quotes, the editor at /quotes/new and
// /quotes/<id> (lines and discount in the query string).
export default function Quotes() {
  const { token } = useAuth()
  const { editingId, openNew, close } = useRoutedEditor('/quotes')
  const { open } = useStackNavigation()
  // A new quote's first save moves the URL to its id; the editor stays as
  // it is (same key) rather than loading the quote again.
  const [createdId, setCreatedId] = useState<string | null>(null)
  const key = editingId !== null && editingId === createdId ? NEW_RECORD : editingId
  // Back on the list, a quote opened from it loads as saved.
  useEffect(() => { if (editingId === null) setCreatedId(null) }, [editingId])

  return (
    <div className="flex flex-col h-full">
      {editingId === null
        ? <SavedQuotesList token={token ?? ''} onOpen={open} onNew={() => { setCreatedId(null); openNew() }} />
        : <QuoteEditor key={key} token={token ?? ''} quoteId={editingId === NEW_RECORD || editingId === createdId ? null : editingId}
            onCreated={setCreatedId} onClose={close} />}
    </div>
  )
}
