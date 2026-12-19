import { useCallback, useEffect, useState } from 'react'
import i18next from 'i18next'
import * as api from '../api'
import type { Collection, CollectionInput } from '../types'
import { apiErrorText } from '../../api/apiErrorText'

export function useCollections(token: string) {
  const [collections, setCollections] = useState<Collection[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  const refresh = useCallback(async () => {
    setLoading(true)
    try {
      setCollections((await api.listCollections(token)).items)
      setError('')
    } catch (err) {
      setError(apiErrorText(err) ?? i18next.t('collections:list.loadFailed'))
    } finally {
      setLoading(false)
    }
  }, [token])

  useEffect(() => {
    void refresh()
  }, [refresh])

  const save = async (id: string | null, input: CollectionInput, productIds?: string[]): Promise<Collection> => {
    // A collection goes with its products, in one call: one rule, never
    // half-saved (#231 for a new one, #243 for an existing one).
    const products = input.type === 'manual' ? productIds : undefined
    let saved: Collection
    if (id) {
      saved = await api.updateCollection(token, id, input, products)
    } else {
      saved = products ? await api.createCollection(token, input, products) : await api.createCollection(token, input)
    }
    await refresh()
    return saved
  }

  const remove = async (id: string) => {
    await api.deleteCollection(token, id)
    setCollections(cs => cs.filter(c => c.id !== id))
  }

  return { collections, loading, error, save, remove }
}
