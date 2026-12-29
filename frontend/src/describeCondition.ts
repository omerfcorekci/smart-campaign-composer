import type { Condition } from './api'

const cityList = new Intl.ListFormat('en', { type: 'disjunction' })
const lira = new Intl.NumberFormat('en', { style: 'currency', currency: 'TRY', maximumFractionDigits: 0 })

/** Says in plain words who a condition selects. */
export function describeCondition(condition: Condition): string {
  switch (condition.type) {
    case 'all_users':
      return 'All users'
    case 'city':
      return `${condition.operator === 'in' ? 'Lives in' : 'Does not live in'} ${cityList.format(condition.cities)}`
    case 'event_count': {
      const added = condition.event === 'cart_add'
      if (condition.operator === 'at_most' && condition.count === 0) {
        return `${added ? 'Did not add a product to the cart' : 'Did not buy anything'} ${describePeriod(condition)}`
      }
      const times = `${condition.count} ${condition.count === 1 ? 'time' : 'times'}`
      return `${added ? 'Added a product to the cart' : 'Bought something'} ${describeThreshold(condition.operator)} ${times} ${describePeriod(condition)}`
    }
    case 'abandoned_cart':
      return `Has not bought anything since the last time they added a product to the cart ${describePeriod(condition)}`
    case 'purchase_total':
      return `Spent ${describeThreshold(condition.operator)} ${lira.format(condition.amount)} ${describePeriod(condition)}`
  }
}

function describeThreshold(operator: 'at_least' | 'at_most'): string {
  return operator === 'at_least' ? 'at least' : 'at most'
}

function describePeriod(condition: Extract<Condition, { period: string }>): string {
  if (condition.period === 'all_time') return 'at any time'
  return condition.days === 1 ? 'in the last day' : `in the last ${condition.days} days`
}
