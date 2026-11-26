import { codedRequest } from '../settings/codedRequest'
import { appEnv } from '../config/appEnv'
import type { ModuleId, ModuleState } from './modules'

function url(path = ''): string {
  return `${appEnv().VITE_API_BASE_URL}/settings/modules${path}`
}

// GET /settings/modules: every module in menu order and whether it is on.
export function listModules(token: string): Promise<ModuleState[]> {
  return codedRequest<ModuleState[]>('GET', url(), token)
}

// PUT /settings/modules/{id} (owner/admin): returns the whole list, since
// one change can affect others. A 422 carries MODULE_MANDATORY,
// MODULE_REQUIREMENT_OFF or MODULE_IN_USE.
export function updateModule(token: string, id: ModuleId, enabled: boolean): Promise<ModuleState[]> {
  return codedRequest<ModuleState[]>('PUT', url(`/${id}`), token, { enabled })
}
