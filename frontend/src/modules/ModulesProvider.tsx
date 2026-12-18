import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import { listModules, updateModule } from './api'
import { isOnFor, type IsModuleOn, type ModuleId, type ModuleState } from './modules'
import { showApiError } from '../components/common/errorToast'

export interface ModulesState {
  // The shop's modules; null until loaded.
  modules: ModuleState[] | null
  // True once the list loaded or failed to (then the defaults stand).
  ready: boolean
  isOn: IsModuleOn
  setEnabled: (id: ModuleId, enabled: boolean) => Promise<void>
}

const ModulesContext = createContext<ModulesState | null>(null)

// ModulesProvider loads which modules the shop has on, for the menu,
// search, shortcuts and page routes.
export function ModulesProvider({ token, children }: { token: string; children: ReactNode }) {
  const [modules, setModules] = useState<ModuleState[] | null>(null)
  const [ready, setReady] = useState(false)

  useEffect(() => {
    let cancelled = false
    // Until (or if never) loaded, the defaults stand; pages still work.
    listModules(token)
      .then(list => { if (!cancelled) setModules(list) })
      .catch(showApiError)
      .finally(() => { if (!cancelled) setReady(true) })
    return () => { cancelled = true }
  }, [token])

  const setEnabled = useCallback(async (id: ModuleId, enabled: boolean) => {
    setModules(await updateModule(token, id, enabled))
  }, [token])

  const value = useMemo(() => ({ modules, ready, isOn: isOnFor(modules), setEnabled }), [modules, ready, setEnabled])
  return <ModulesContext.Provider value={value}>{children}</ModulesContext.Provider>
}

// Outside a provider (tests, the scanner app) every default-on module is on.
const FALLBACK: ModulesState = { modules: null, ready: true, isOn: isOnFor(null), setEnabled: async () => {} }

export function useModules(): ModulesState {
  return useContext(ModulesContext) ?? FALLBACK
}
