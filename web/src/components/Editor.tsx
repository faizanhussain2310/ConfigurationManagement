import { useState, useEffect } from 'react'
import CodeMirror from '@uiw/react-codemirror'
import { json } from '@codemirror/lang-json'
import { Rule, api } from '../api/client'

interface Props {
  rule: Rule
  draftTree: any
  onTreeChange: (tree: any) => void
  treeDirty: boolean
  onSave: (rule: Rule) => void
  onDelete: () => void
  showToast: (msg: string, type?: 'success' | 'error') => void
}

export default function Editor({ rule, draftTree, onTreeChange, treeDirty, onSave, onDelete, showToast }: Props) {
  const [name, setName] = useState(rule.name)
  const [description, setDescription] = useState(rule.description)
  const [type, setType] = useState(rule.type)
  const [status, setStatus] = useState(rule.status)
  const [environment, setEnvironment] = useState(rule.environment || 'production')
  const [activeFrom, setActiveFrom] = useState(rule.active_from || '')
  const [activeUntil, setActiveUntil] = useState(rule.active_until || '')
  const [treeJson, setTreeJson] = useState(JSON.stringify(draftTree ?? rule.tree, null, 2))
  const [defaultJson, setDefaultJson] = useState(
    rule.default_value != null ? JSON.stringify(rule.default_value, null, 2) : ''
  )
  const [jsonError, setJsonError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    setName(rule.name)
    setDescription(rule.description)
    setType(rule.type)
    setStatus(rule.status)
    setEnvironment(rule.environment || 'production')
    setActiveFrom(rule.active_from || '')
    setActiveUntil(rule.active_until || '')
    setTreeJson(JSON.stringify(draftTree ?? rule.tree, null, 2))
    setDefaultJson(rule.default_value != null ? JSON.stringify(rule.default_value, null, 2) : '')
    setJsonError(null)
  }, [rule.id, rule.version])

  useEffect(() => {
    // When the visual editor mutates the shared tree, reflect it in the JSON view.
    setTreeJson(JSON.stringify(draftTree ?? rule.tree, null, 2))
  }, [draftTree])

  const handleSave = async () => {
    let tree: any
    try {
      tree = JSON.parse(treeJson)
      setJsonError(null)
    } catch {
      setJsonError('Invalid JSON in tree')
      return
    }

    let defaultValue = undefined
    if (defaultJson.trim()) {
      try {
        defaultValue = JSON.parse(defaultJson)
      } catch {
        setJsonError('Invalid JSON in default value')
        return
      }
    }

    setSaving(true)
    try {
      const updated = await api.updateRule(rule.id, {
        name,
        description,
        type: type as any,
        status: status as any,
        environment,
        tree,
        default_value: defaultValue,
        active_from: activeFrom || null,
        active_until: activeUntil || null,
      })
      onSave(updated)
    } catch (err: any) {
      showToast(err.message, 'error')
    } finally {
      setSaving(false)
    }
  }

  const handleDelete = async () => {
    if (!confirm(`Delete rule "${rule.name}"? This cannot be undone.`)) return
    try {
      await api.deleteRule(rule.id)
      onDelete()
    } catch (err: any) {
      showToast(err.message, 'error')
    }
  }

  const handleDuplicate = async () => {
    try {
      const dup = await api.duplicate(rule.id)
      showToast(`Duplicated as ${dup.id}`)
    } catch (err: any) {
      showToast(err.message, 'error')
    }
  }

  const handleExport = () => {
    window.open(api.exportRule(rule.id), '_blank')
  }

  return (
    <div>
      <div className="toolbar">
        <span style={{ fontSize: 13, color: 'var(--text-secondary)' }}>
          {rule.id} &middot; v{rule.version}
        </span>
        <div className="toolbar-spacer" />
        <button onClick={handleExport}>Export</button>
        <button onClick={handleDuplicate}>Duplicate</button>
        <button className="danger" onClick={handleDelete}>Delete</button>
      </div>

      <div className="card">
        <div className="form-row">
          <div className="form-group">
            <label>Name</label>
            <input value={name} onChange={e => setName(e.target.value)} style={{ width: '100%' }} />
          </div>
          <div className="form-group">
            <label>Type</label>
            <select value={type} onChange={e => setType(e.target.value as any)} style={{ width: '100%' }}>
              <option value="feature_flag">Feature Flag</option>
              <option value="decision_tree">Decision Tree</option>
              <option value="kill_switch">Kill Switch</option>
              <option value="composite">Composite</option>
              <option value="config">Config</option>
            </select>
          </div>
          <div className="form-group">
            <label>Status</label>
            <select value={status} onChange={e => setStatus(e.target.value as any)} style={{ width: '100%' }}>
              <option value="active">Active</option>
              <option value="draft">Draft</option>
              <option value="disabled">Disabled</option>
            </select>
          </div>
          <div className="form-group">
            <label>Environment</label>
            <select value={environment} onChange={e => setEnvironment(e.target.value)} style={{ width: '100%' }}>
              <option value="production">Production</option>
              <option value="staging">Staging</option>
              <option value="development">Development</option>
            </select>
          </div>
        </div>
        <div className="form-group">
          <label>Description</label>
          <input value={description} onChange={e => setDescription(e.target.value)} style={{ width: '100%' }} />
        </div>
        <div className="form-row">
          <div className="form-group">
            <label>Active From (optional)</label>
            <input
              type="datetime-local"
              value={activeFrom ? activeFrom.slice(0, 16) : ''}
              onChange={e => setActiveFrom(e.target.value ? new Date(e.target.value).toISOString() : '')}
              style={{ width: '100%' }}
            />
          </div>
          <div className="form-group">
            <label>Active Until (optional)</label>
            <input
              type="datetime-local"
              value={activeUntil ? activeUntil.slice(0, 16) : ''}
              onChange={e => setActiveUntil(e.target.value ? new Date(e.target.value).toISOString() : '')}
              style={{ width: '100%' }}
            />
          </div>
        </div>
      </div>

      <div className="card">
        <label style={{ fontSize: 12, fontWeight: 500, color: 'var(--text-secondary)', marginBottom: 4, display: 'block' }}>
          Decision Tree
        </label>
        {jsonError && (
          <div style={{ color: 'var(--danger)', fontSize: 12, marginBottom: 8, padding: '4px 8px', background: 'rgba(248,81,73,0.1)', borderRadius: 4 }}>
            {jsonError}
          </div>
        )}
        <CodeMirror
          value={treeJson}
          onChange={(val) => {
            setTreeJson(val)
            try { onTreeChange(JSON.parse(val)) } catch { /* keep last valid tree */ }
          }}
          extensions={[json()]}
          theme="dark"
          height="300px"
          basicSetup={{ lineNumbers: true, foldGutter: true }}
        />
      </div>

      <div className="card">
        <label style={{ fontSize: 12, fontWeight: 500, color: 'var(--text-secondary)', marginBottom: 4, display: 'block' }}>
          Default Value (optional)
        </label>
        <CodeMirror
          value={defaultJson}
          onChange={setDefaultJson}
          extensions={[json()]}
          theme="dark"
          height="60px"
          basicSetup={{ lineNumbers: false }}
        />
      </div>

      <div className="actions">
        {treeDirty && <span className="unsaved-indicator">unsaved changes</span>}
        <button className="primary" onClick={handleSave} disabled={saving}>
          {saving ? 'Saving...' : 'Save'}
        </button>
      </div>
    </div>
  )
}
