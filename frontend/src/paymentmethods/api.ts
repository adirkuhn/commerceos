import { appEnv } from '../config/appEnv'
import { codedRequest } from '../settings/codedRequest'
import type { PaymentMethodInput, PaymentMethods } from './types'

const base = () => `${appEnv().VITE_API_BASE_URL}/payment-methods`

/** Every payment method the shop set or its orders carry, and the accounts one can be paid into. */
export const listPaymentMethods = (token: string) => codedRequest<PaymentMethods>('GET', base(), token)

/** Sets the methods given, whole; the others stay as they are. */
export const updatePaymentMethods = (token: string, methods: PaymentMethodInput[]) =>
  codedRequest<PaymentMethods>('PUT', base(), token, { methods })
