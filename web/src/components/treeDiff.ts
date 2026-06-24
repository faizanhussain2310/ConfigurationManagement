// A single structural difference between two decision-tree nodes.
export interface TreeChange {
  path: string   // dot path to the differing node, e.g. "then.else.condition"
  kind: 'condition' | 'value' | 'structure'
  before: unknown
  after: unknown
}

// diffTrees walks two parsed decision trees in parallel and returns the list of
// nodes that differ. Empty array == identical (GAP-022).
export function diffTrees(a: any, b: any, path = ''): TreeChange[] {
  const changes: TreeChange[] = []

  const aNull = a == null
  const bNull = b == null
  if (aNull || bNull) {
    if (aNull !== bNull) {
      changes.push({ path: path || '(root)', kind: 'structure', before: a, after: b })
    }
    return changes
  }

  // Leaf value comparison.
  const aHasValue = Object.prototype.hasOwnProperty.call(a, 'value') && !a.condition
  const bHasValue = Object.prototype.hasOwnProperty.call(b, 'value') && !b.condition
  if (aHasValue || bHasValue) {
    if (JSON.stringify(a.value) !== JSON.stringify(b.value)) {
      changes.push({ path: path || '(root)', kind: 'value', before: a.value, after: b.value })
    }
  }

  // Condition comparison.
  if (a.condition || b.condition) {
    if (JSON.stringify(a.condition) !== JSON.stringify(b.condition)) {
      changes.push({ path: join(path, 'condition'), kind: 'condition', before: a.condition, after: b.condition })
    }
  }

  // Recurse into branches.
  if (a.then || b.then) changes.push(...diffTrees(a.then, b.then, join(path, 'then')))
  if (a.else || b.else) changes.push(...diffTrees(a.else, b.else, join(path, 'else')))

  return changes
}

function join(base: string, seg: string): string {
  return base ? `${base}.${seg}` : seg
}
