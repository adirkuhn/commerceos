// URLs for the Message Center page -- each tab, and the record open inside
// it, is addressable so a refresh or Back keeps the user in place:
//   /message-center                     Templates tab (default)
//   /message-center/rules|conversations|look other tabs (look: the
//                                       built-in emails' colour and logo)
//   /message-center/templates/<new|id>  template editor
//   /message-center/templates/<id>/design  visual email editor
//   /message-center/rules/<new|id>      automation rule editor
//   /message-center/conversations/<e164>  selected WhatsApp thread
//   /message-center/sent[/<id>]          sent messages (email + WhatsApp) / one message
//     ?sales_order_id= / ?customer_id=   only the messages about one order / to one customer
export const MESSAGE_CENTER_PATH = '/message-center'

export const MESSAGE_CENTER_TABS = ['templates', 'rules', 'sent', 'conversations', 'look'] as const
export type MessageCenterTab = typeof MESSAGE_CENTER_TABS[number]
export const DEFAULT_MESSAGE_CENTER_TAB: MessageCenterTab = 'templates'

export function messageCenterTabPath(tab: MessageCenterTab): string {
  return tab === DEFAULT_MESSAGE_CENTER_TAB ? MESSAGE_CENTER_PATH : `${MESSAGE_CENTER_PATH}/${tab}`
}

export const TEMPLATES_PATH = `${MESSAGE_CENTER_PATH}/templates`
export const RULES_PATH = `${MESSAGE_CENTER_PATH}/rules`
export const CONVERSATIONS_PATH = `${MESSAGE_CENTER_PATH}/conversations`
export const SENT_PATH = `${MESSAGE_CENTER_PATH}/sent`

export const DESIGN_VIEW = 'design'

export function templateDesignPath(id: string): string {
  return `${TEMPLATES_PATH}/${encodeURIComponent(id)}/${DESIGN_VIEW}`
}

// One sent message's own page.
export function sentMessagePath(id: string): string {
  return `${SENT_PATH}/${encodeURIComponent(id)}`
}

// The Sent list's URL params for the messages about one sales order or to
// one customer -- other pages deep-link to the filtered list with these.
export const SENT_ORDER_PARAM = 'sales_order_id'
export const SENT_CUSTOMER_PARAM = 'customer_id'

export interface SentListFilter {
  sales_order_id?: string
  customer_id?: string
}

// sentListPath is the Sent list filtered to one order or customer.
export function sentListPath(filter: SentListFilter): string {
  const params = new URLSearchParams()
  if (filter.sales_order_id) params.set(SENT_ORDER_PARAM, filter.sales_order_id)
  if (filter.customer_id) params.set(SENT_CUSTOMER_PARAM, filter.customer_id)
  const query = params.toString()
  return query ? `${SENT_PATH}?${query}` : SENT_PATH
}
