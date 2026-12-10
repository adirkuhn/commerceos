import { CodedApiError } from '../api/codedApiError'

// The code a module's routes answer while the shop has it turned off
// (backend middleware.RequireModule).
export const MODULE_OFF = 'MODULE_OFF'

export function isModuleOff(err: unknown): boolean {
  return err instanceof CodedApiError && err.code === MODULE_OFF
}
