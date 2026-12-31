import { describe, expect, it } from 'vitest'
import { groupByTopic, topicOf, TEMPLATE_TOPICS } from '../templateTopics'
import type { MessageCategory } from '../types'

const tpl = (id: string, category: MessageCategory) => ({ id, category })

describe('template topics', () => {
  it('puts each category under its topic, orders and refunds together', () => {
    expect(topicOf('purchase')).toBe('orders')
    expect(topicOf('order_status')).toBe('orders')
    expect(topicOf('tracking')).toBe('shipping')
    expect(topicOf('invoices')).toBe('invoices')
    expect(topicOf('quotes')).toBe('quotes')
    expect(topicOf('account')).toBe('account')
    expect(topicOf('suppliers')).toBe('suppliers')
    expect(topicOf('staff')).toBe('team')
    expect(topicOf('stock_info')).toBe('stock')
    expect(topicOf('custom')).toBe('other')
  })

  it('groups in the topics\' order, keeping each group\'s own order, and leaves out empty topics', () => {
    const groups = groupByTopic([tpl('a', 'custom'), tpl('b', 'tracking'), tpl('c', 'purchase'), tpl('d', 'order_status'), tpl('e', 'tracking')])

    expect(groups.map(g => g.topic)).toEqual(['orders', 'shipping', 'other'])
    expect(groups[0].templates.map(t => t.id)).toEqual(['c', 'd'])
    expect(groups[1].templates.map(t => t.id)).toEqual(['b', 'e'])
  })

  it('every topic is listed once', () => {
    expect(new Set(TEMPLATE_TOPICS).size).toBe(TEMPLATE_TOPICS.length)
  })
})
