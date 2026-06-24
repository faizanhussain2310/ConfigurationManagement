import { describe, it, expect } from 'vitest'
import { diffTrees } from './treeDiff'

describe('diffTrees (GAP-022)', () => {
  it('reports no changes for identical trees', () => {
    const t = { condition: { field: 'x', op: 'eq', value: 1 }, then: { value: true }, else: { value: false } }
    expect(diffTrees(t, JSON.parse(JSON.stringify(t)))).toHaveLength(0)
  })

  it('detects a changed leaf value', () => {
    const a = { condition: { field: 'x', op: 'eq', value: 1 }, then: { value: true }, else: { value: false } }
    const b = { condition: { field: 'x', op: 'eq', value: 1 }, then: { value: 'CHANGED' }, else: { value: false } }
    const changes = diffTrees(a, b)
    expect(changes.some(c => c.path === 'then')).toBe(true)
  })

  it('detects a changed condition operand', () => {
    const a = { condition: { field: 'age', op: 'gte', value: 18 }, then: { value: true }, else: { value: false } }
    const b = { condition: { field: 'age', op: 'gte', value: 21 }, then: { value: true }, else: { value: false } }
    const changes = diffTrees(a, b)
    expect(changes.some(c => c.path === 'condition')).toBe(true)
  })
})
