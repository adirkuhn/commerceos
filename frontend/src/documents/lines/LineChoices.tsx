import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { createVatCode, getLineUsage } from '../../bookkeeping/api'
import type { LineUsage, VatCode } from '../../bookkeeping/types'
import { vatCodesChanged } from '../../bookkeeping/vatCodesVersion'

// What line pickers offer beyond the lists they are given: the shop's
// most used VAT codes and categories (loaded when a picker first asks),
// and adding a VAT code, for those allowed to.
export interface LineChoices {
  usage: LineUsage | null
  load: () => void
  addVatCode?: (name: string, rateBasisPoints: number) => Promise<VatCode>
}

const none: LineChoices = { usage: null, load: () => {} }
const Context = createContext<LineChoices>(none)

export function LineChoicesProvider({ token, canAddVat, children }: { token: string; canAddVat: boolean; children: ReactNode }) {
  const [usage, setUsage] = useState<LineUsage | null>(null)
  const asked = useRef<string | null>(null)
  useEffect(() => { asked.current = null; setUsage(null) }, [token])

  const load = useCallback(() => {
    if (asked.current === token) return
    asked.current = token
    getLineUsage(token).then(setUsage).catch(() => setUsage({ vat_code_ids: [], category_ids: [] }))
  }, [token])

  const addVatCode = useCallback(async (name: string, rate: number) => {
    const code = await createVatCode(token, name, rate)
    vatCodesChanged()
    return code
  }, [token])

  const value = useMemo(() => ({ usage, load, ...(canAddVat && { addVatCode }) }), [usage, load, canAddVat, addVatCode])
  return <Context.Provider value={value}>{children}</Context.Provider>
}

// The line choices; the most used are loaded on first use.
export function useLineChoices(): LineChoices {
  const choices = useContext(Context)
  const { load } = choices
  useEffect(() => { load() }, [load])
  return choices
}

// What a new line starts with: the most used VAT code among codes (else
// the shop's default sales code) and the most used category (null: the
// sales account). ready: the most used are known.
export function useLineDefaults(codes: VatCode[]): { vatCode: VatCode | null; ledgerAccountId: string | null; ready: boolean } {
  const { usage } = useLineChoices()
  return useMemo(() => {
    const used = usage?.vat_code_ids.map(id => codes.find(c => c.id === id)).find(c => c !== undefined)
    return { vatCode: used ?? codes.find(c => c.is_default) ?? null, ledgerAccountId: usage?.category_ids[0] || null, ready: usage !== null }
  }, [usage, codes])
}
