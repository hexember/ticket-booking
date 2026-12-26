import { describe, expect, it } from 'vitest'
import { money, totalPrice } from './format'

describe('prices', () => {
  it('shows cents only when there are some', () => {
    expect(money(10000)).toBe('$100')
    expect(money(1050)).toBe('$10.50')
  })
  it('adds up the chosen seats', () => {
    expect(totalPrice([{ price_cents: 10000 }, { price_cents: 5000 }, { price_cents: 1000 }])).toBe('$160')
    expect(totalPrice([])).toBe('$0')
  })
})
