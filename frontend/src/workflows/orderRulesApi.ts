import { appEnv } from '../config/appEnv'
import { codedRequest } from '../settings/codedRequest'

// Order -> invoice rules (backend/api/workflows/openapi.yaml).

export type OrderRuleSource = 'pos' | 'manual' | 'woocommerce' | 'bol' | 'whatsapp' | 'internal'
export type OrderRuleStatus = 'processing' | 'on-hold' | 'awaiting_payment' | 'shipped' | 'completed'
export type OrderRuleAction = 'draft' | 'issue'

export interface OrderRuleInput {
  name: string
  enabled: boolean
  /** Empty is any channel. */
  sources: OrderRuleSource[]
  /** Empty is any payment method. */
  payment_methods: string[]
  trigger_status: OrderRuleStatus
  action: OrderRuleAction
  /** Only with action issue. */
  send_email: boolean
  /** Record a paid order's payment on the account of its payment method; only with action issue. */
  settle: boolean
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

/** The financial account orders paid one way are paid into. */
export interface OrderRulePaymentAccount {
  payment_method: string
  account_id: string
}

/** The shop's settings for every order rule. */
export interface OrderRuleSettings {
  /** Who an invoice for a sale without a customer is addressed to; empty is the standard name. */
  walk_in_name: string
  payment_accounts: OrderRulePaymentAccount[]
}

export const getOrderRuleSettings = (token: string) => codedRequest<OrderRuleSettings>('GET', `${api()}/order-invoice-rule-settings`, token)
export const updateOrderRuleSettings = (token: string, input: OrderRuleSettings) =>
  codedRequest<OrderRuleSettings>('PUT', `${api()}/order-invoice-rule-settings`, token, input)
