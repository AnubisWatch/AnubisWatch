import { useEffect, useState } from 'react'
import { api, type CustomDashboard, type WidgetConfig } from '../api/client'

export interface DashboardSettings {
  name: string
  description: string
  refresh_sec: number
  /** Set only for a new dashboard. */
  widgets?: WidgetConfig[]
}

type Template = Pick<CustomDashboard, 'id' | 'name' | 'description' | 'refresh_sec' | 'widgets'>

const field = 'w-full bg-gray-800 border border-gray-700 rounded-lg px-3 py-2 text-white'
const caption = 'text-sm font-medium text-gray-300 block mb-2'
const refreshChoices = [
  { value: 0, label: 'Manual only' },
  { value: 30, label: '30 seconds' },
  { value: 60, label: '1 minute' },
  { value: 300, label: '5 minutes' },
]

/** Name, description and refresh of a dashboard; a new one can start from a template. */
export function DashboardForm({ dashboard, saving, error, onSubmit, onCancel }: {
  dashboard?: CustomDashboard
  saving: boolean
  error: string
  onSubmit: (settings: DashboardSettings) => void
  onCancel: () => void
}) {
  const [name, setName] = useState(dashboard?.name ?? '')
  const [description, setDescription] = useState(dashboard?.description ?? '')
  const [refreshSec, setRefreshSec] = useState(dashboard?.refresh_sec ?? 60)
  const [templates, setTemplates] = useState<Template[]>([])
  const [templateId, setTemplateId] = useState('')
  const template = templates.find((t) => t.id === templateId)
  const isNew = !dashboard

  useEffect(() => {
    if (!isNew) return
    let active = true
    // Without templates an empty dashboard can still be made.
    Promise.resolve(api.get<Template[]>('/dashboards/templates')).then(
      (list) => { if (active && Array.isArray(list)) setTemplates(list) },
      () => {},
    )
    return () => { active = false }
  }, [isNew])

  const handleSubmit = (event: React.FormEvent) => {
    event.preventDefault()
    onSubmit({
      name: name.trim() || template?.name || 'New Dashboard',
      description: description.trim(),
      refresh_sec: refreshSec,
      ...(isNew ? { widgets: template?.widgets ?? [] } : {}),
    })
  }

  return (
    <form onSubmit={handleSubmit} aria-label={isNew ? 'New dashboard' : 'Dashboard settings'} className="bg-gray-900/80 border border-gray-700/50 rounded-2xl p-6 space-y-5">
      {templates.length > 0 && (
        <div>
          <label htmlFor="dashboard-template" className={caption}>Start with</label>
          <select id="dashboard-template" value={templateId} onChange={(e) => setTemplateId(e.target.value)} className={field}>
            <option value="">An empty dashboard</option>
            {templates.map((t) => <option key={t.id} value={t.id}>{t.name}: {t.description}</option>)}
          </select>
        </div>
      )}
      <div>
        <label htmlFor="dashboard-name" className={caption}>Name</label>
        <input id="dashboard-name" value={name} onChange={(e) => setName(e.target.value)} className={field} placeholder={template?.name ?? 'New Dashboard'} required={!isNew} />
      </div>
      <div>
        <label htmlFor="dashboard-description" className={caption}>Description</label>
        <textarea id="dashboard-description" value={description} onChange={(e) => setDescription(e.target.value)} className={`${field} min-h-20`} placeholder="Optional" />
      </div>
      <div>
        <label htmlFor="dashboard-refresh" className={caption}>Refresh Interval</label>
        <select id="dashboard-refresh" value={refreshSec} onChange={(e) => setRefreshSec(Number(e.target.value))} className={field}>
          {!refreshChoices.some((c) => c.value === refreshSec) && <option value={refreshSec}>{refreshSec} seconds</option>}
          {refreshChoices.map((c) => <option key={c.value} value={c.value}>{c.label}</option>)}
        </select>
      </div>
      {error && <p role="alert" className="text-sm text-rose-400">{error}</p>}
      <div className="flex items-center gap-3 pt-2">
        <button type="submit" disabled={saving} className="px-4 py-2 bg-amber-500/20 border border-amber-500/40 text-amber-400 rounded-lg text-sm font-medium hover:bg-amber-500/30 transition-all disabled:opacity-60">
          {isNew ? (saving ? 'Creating...' : 'Create Dashboard') : saving ? 'Saving...' : 'Save Settings'}
        </button>
        <button type="button" onClick={onCancel} className="px-4 py-2 bg-gray-800 border border-gray-700 text-gray-400 rounded-lg text-sm hover:text-white transition-all">
          Cancel
        </button>
      </div>
    </form>
  )
}
