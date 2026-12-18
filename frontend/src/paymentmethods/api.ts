import { appEnv } from '../config/appEnv'
import { codedRequest } from '../settings/codedRequest'
import type { PaymentChannel, PaymentMethodDetail, PaymentMethodInput, PaymentMethodRef, PaymentMethods } from './types'

const base = () => `${appEnv().VITE_API_BASE_URL}/payment-methods`

/** Every payment method the shop set or its orders carry, and the accounts one can be paid into. */
export const listPaymentMethods = (token: string) => codedRequest<PaymentMethods>('GET', base(), token)

/**
 * Sets the methods given, whole, and unsets those in unset (back to never
 * saved); the others stay as they are.
 */
export const updatePaymentMethods = (token: string, methods: PaymentMethodInput[], unset: PaymentMethodRef[] = []) =>
  codedRequest<PaymentMethods>('PUT', base(), token, { methods, unset })

/** One method, by channel and code, with its last three orders. */
export const getPaymentMethod = (token: string, channel: PaymentChannel, code: string) =>
  codedRequest<PaymentMethodDetail>('GET', `${appEnv().VITE_API_BASE_URL}/payment-method?${new URLSearchParams({ channel, code })}`, token)
