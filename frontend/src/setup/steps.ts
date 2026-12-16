import type { SetupStep } from './types'
import { PAYMENT_METHODS_PATH } from '../paymentmethods/paths'

// Where each step is set up. The timezone and the modules can also be
// confirmed right on the checklist.
export const SETUP_PATHS: Record<SetupStep, string> = {
  company: '/settings/company',
  timezone: '/settings/localization',
  modules: '/settings/modules',
  email: '/integrations',
  layout: '/settings/layouts',
  chart: '/settings/chart',
  periods: '/settings/bookkeeping',
  bank: '/bank',
  workflow: '/settings/workflows',
  payment_methods: PAYMENT_METHODS_PATH,
}
