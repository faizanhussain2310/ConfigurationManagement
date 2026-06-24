import { useState, useEffect } from 'react'
import { api } from '../api/client'
import { diffTrees, TreeChange } from './treeDiff'

interface Props {
  ruleId: string
  fromVersion: number
  toVersion: number
}

export default function DiffView({ ruleId, fromVersion, toVersion }: Props) {
  const [changes, setChanges] = useState<TreeChange[] | null>(null)
  const [meta, setMeta] = useState<{ from: any; to: any } | null>(null)
  const [loading, setLoading] = useState(true)

  useEffect(() => {
    let cancelled = false
    setLoading(true)
    Promise.all([
      api.getVersion(ruleId, fromVersion),
      api.getVersion(ruleId, toVersion),
    ])
      .then(([from, to]) => {
        if (cancelled) return
        setMeta({ from, to })
        const a = typeof from.tree === 'string' ? JSON.parse(from.tree) : from.tree
        const b = typeof to.tree === 'string' ? JSON.parse(to.tree) : to.tree
        setChanges(diffTrees(a, b))
      })
      .catch(() => { if (!cancelled) setChanges(null) })
      .finally(() => { if (!cancelled) setLoading(false) })
    return () => { cancelled = true }
  }, [ruleId, fromVersion, toVersion])

  if (loading) return <div style={{ color: 'var(--text-secondary)', padding: 8 }}>Loading diff…</div>
  if (!meta) return <div style={{ padding: 8 }}>Could not load versions.</div>

  return (
    <div className="card" style={{ marginTop: 8 }}>
      <div style={{ fontSize: 12, fontWeight: 500, marginBottom: 8, color: 'var(--text-secondary)' }}>
        Changes: v{fromVersion} → v{toVersion}
      </div>
      {meta.from.name !== meta.to.name && (
        <div className="diff-row">Name: {meta.from.name} → <span className="diff-added">{meta.to.name}</span></div>
      )}
      {meta.from.status !== meta.to.status && (
        <div className="diff-row">Status: {meta.from.status} → <span className="diff-added">{meta.to.status}</span></div>
      )}
      {changes && changes.length === 0 && <div className="diff-row">Tree unchanged.</div>}
      {changes && changes.length > 0 && (
        <div>
          <div style={{ fontSize: 11, color: 'var(--text-muted)', margin: '6px 0 2px' }}>Tree changes:</div>
          {changes.map((c, i) => (
            <div key={i} className="diff-row" style={{ fontFamily: 'monospace', fontSize: 11 }}>
              <span className="diff-path">{c.path}</span> [{c.kind}]:{' '}
              <span className="diff-removed">{JSON.stringify(c.before)}</span>{' → '}
              <span className="diff-added">{JSON.stringify(c.after)}</span>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}
