import { SETTINGS_PATH } from '../settings/settingsPaths'

/** Settings > Workflows. */
export const WORKFLOWS_PATH = `${SETTINGS_PATH}/workflows`

/** Where a workflow is edited ("new" makes one). */
export const workflowPath = (id: string) => `${WORKFLOWS_PATH}/${encodeURIComponent(id)}`
