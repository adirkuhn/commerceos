import { appEnv } from '../config/appEnv'
import { codedRequest } from '../settings/codedRequest'
import type { PaymentMethodKind } from '../paymentmethods/types'

// Order -> invoice rules (backend/api/workflows/openapi.yaml).

export type OrderRuleSource = 'pos' | 'manual' | 'woocommerce' | 'bol' | 'whatsapp' | 'internal'
export type OrderRuleStatus = 'processing' | 'on-hold' | 'awaiting_payment' | 'shipped' | 'completed'
export type OrderRuleAction = 'draft' | 'issue'

export interface OrderRuleInput {
  name: string
  enabled: boolean
  /** Empty is any channel. */
  sources: OrderRuleSource[]
  /**
   * How the order was paid: by code, by the shop's kind of method, into
   * an account, or paid at checkout (any method with an account). All
   * empty and paid_at_checkout off is any payment method.
   */
  payment_methods: string[]
  payment_kinds: Exclude<PaymentMethodKind, ''>[]
  payment_accounts: string[]
  paid_at_checkout: boolean
  trigger_status: OrderRuleStatus
  action: OrderRuleAction
  /** Only with action issue. */
  send_email: boolean
  /** Record a paid order's payment on the account of its payment method; only with action issue. */
  settle: boolean
  /**
   * With action issue: keep the invoice as a draft when a priced line was
   * expected to carry VAT and carries none. Lines at a code zero-rated on
   * purpose (export, reverse charge, exempt) never hold it.
   */
  hold_zero_vat: boolean
}

export interface OrderRule extends OrderRuleInput {
  id: string
  workflow_id: string
  /** The day it was last turned on; older orders are left alone. */
  active_from?: string | null
  created_at: string
  updated_at: string
}

export interface OrderRuleOptions {
  sources: OrderRuleSource[]
  statuses: OrderRuleStatus[]
  payment_methods: { code: string; title: string }[]
}

const api = () => appEnv().VITE_API_BASE_URL
const one = (id: string) => `${api()}/order-invoice-rules/${encodeURIComponent(id)}`

export const listOrderRules = (token: string, workflowId: string) =>
  codedRequest<OrderRule[] | null>('GET', `${api()}/invoice-workflows/${encodeURIComponent(workflowId)}/order-rules`, token).then(l => l ?? [])
export const createOrderRule = (token: string, workflowId: string, input: OrderRuleInput) =>
  codedRequest<OrderRule>('POST', `${api()}/invoice-workflows/${encodeURIComponent(workflowId)}/order-rules`, token, input)
export const updateOrderRule = (token: string, id: string, input: OrderRuleInput) => codedRequest<OrderRule>('PUT', one(id), token, input)
export const deleteOrderRule = (token: string, id: string) => codedRequest<null>('DELETE', one(id), token)
export const getOrderRuleOptions = (token: string) => codedRequest<OrderRuleOptions>('GET', `${api()}/order-invoice-rule-options`, token)

/** The shop's settings for every order rule. */
export interface OrderRuleSettings {
  /** Who an invoice for a sale without a customer is addressed to; empty is the standard name. */
  walk_in_name: string
}

export const getOrderRuleSettings = (token: string) => codedRequest<OrderRuleSettings>('GET', `${api()}/order-invoice-rule-settings`, token)
export const updateOrderRuleSettings = (token: string, input: OrderRuleSettings) =>
  codedRequest<OrderRuleSettings>('PUT', `${api()}/order-invoice-rule-settings`, token, input)
