import type { MessageCategory } from './types'

// The topics the Message Center groups its templates under (#409): what
// the messages are about, in the order a shop goes through them.
export const TEMPLATE_TOPICS = ['orders', 'shipping', 'invoices', 'quotes', 'account', 'suppliers', 'stock', 'team', 'other'] as const
export type TemplateTopic = typeof TEMPLATE_TOPICS[number]

const TOPIC_OF: Record<MessageCategory, TemplateTopic> = {
  purchase: 'orders',
  order_status: 'orders',
  tracking: 'shipping',
  invoices: 'invoices',
  quotes: 'quotes',
  account: 'account',
  suppliers: 'suppliers',
  staff: 'team',
  stock_info: 'stock',
  custom: 'other',
}

export function topicOf(category: MessageCategory): TemplateTopic {
  return TOPIC_OF[category]
}

export interface TopicGroup<T> {
  topic: TemplateTopic
  templates: T[]
}

// groupByTopic is templates by topic, in TEMPLATE_TOPICS' order, each in
// the order given; topics without a template are left out.
export function groupByTopic<T extends { category: MessageCategory }>(templates: T[]): TopicGroup<T>[] {
  return TEMPLATE_TOPICS
    .map(topic => ({ topic, templates: templates.filter(t => topicOf(t.category) === topic) }))
    .filter(g => g.templates.length > 0)
}
