import { useCallback, useEffect, useRef, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { ArrowLeft, ChevronLeft, ChevronRight, Pencil, Plus, RefreshCw, Settings, Trash2 } from 'lucide-react'
import { api } from '../api/client'
import type { CustomDashboard, WidgetConfig } from '../api/client'
import { DashboardForm, type DashboardSettings } from '../components/DashboardForm'
import { WidgetForm } from '../components/WidgetForm'
import { StatWidget } from '../components/widgets/StatWidget'
import { LineChartWidget } from '../components/widgets/LineChartWidget'
import { BarChartWidget } from '../components/widgets/BarChartWidget'
import { GaugeWidget } from '../components/widgets/GaugeWidget'
import { TableWidget } from '../components/widgets/TableWidget'
import type { WidgetProps } from '../components/widgets/WidgetFrame'
import { useSafeTimeout } from '../hooks/useSafeTimeout'
import { useCan } from '../utils/permissions'

const widgetViews: Record<WidgetConfig['type'], React.ComponentType<WidgetProps>> = {
  stat: StatWidget,
  line_chart: LineChartWidget,
  bar_chart: BarChartWidget,
  gauge: GaugeWidget,
  table: TableWidget,
}

// Whole class names, so Tailwind finds them. Phones show one widget per row.
const spans = ['', 'md:col-span-1', 'md:col-span-2', 'md:col-span-3', 'md:col-span-4', 'md:col-span-5', 'md:col-span-6', 'md:col-span-7', 'md:col-span-8', 'md:col-span-9', 'md:col-span-10', 'md:col-span-11', 'md:col-span-12']

const message = (err: unknown, fallback: string) => (err instanceof Error && err.message ? err.message : fallback)

export function DashboardDetail() {
  const later = useSafeTimeout()
  const can = useCan()
  const { id } = useParams<{ id: string }>()
  const navigate = useNavigate()
  const isNewDashboard = !id || id === 'new'
  const [dashboard, setDashboard] = useState<CustomDashboard | null>(null)
  const [loadError, setLoadError] = useState('')
  const [loading, setLoading] = useState(true)
  const [editing, setEditing] = useState(false)
  const [refreshing, setRefreshing] = useState(false)
  // The open form: the dashboard's settings, a new widget, or a widget's ID.
  const [form, setForm] = useState<'' | 'settings' | 'add' | { widget: string }>('')
  const [refreshKey, setRefreshKey] = useState(0)
  const [saving, setSaving] = useState(false)
  const [saveError, setSaveError] = useState('')
  const requestSequence = useRef(0)
  const saveSequence = useRef(0)

  useEffect(() => {
    setSaving(false)
    setSaveError('')
    setForm('')
    setEditing(false)
    return () => { saveSequence.current += 1 }
  }, [id])

  const load = useCallback(async () => {
    const sequence = ++requestSequence.current
    try {
      const result = await api.get<CustomDashboard>(`/dashboards/${id}`)
      if (sequence !== requestSequence.current) return
      // Tolerate a widgets: null record from an older server.
      setDashboard({ ...result, widgets: Array.isArray(result.widgets) ? result.widgets : [] })
      setLoadError('')
      setRefreshKey((key) => key + 1)
    } catch (err) {
      if (sequence === requestSequence.current) setLoadError(message(err, 'Failed to load the dashboard'))
    }
  }, [id])

  useEffect(() => {
    setDashboard(null)
    setLoadError('')
    if (isNewDashboard) {
      setLoading(false)
    } else {
      setLoading(true)
      const sequence = requestSequence.current + 1
      load().finally(() => {
        if (sequence === requestSequence.current) setLoading(false)
      })
    }
    return () => { requestSequence.current += 1 }
  }, [isNewDashboard, load])

  // While editing, a refresh could put back what is being changed.
  const refreshSec = dashboard?.refresh_sec ?? 0
  useEffect(() => {
    if (isNewDashboard || editing || refreshSec <= 0) return
    const interval = setInterval(load, refreshSec * 1000)
    return () => clearInterval(interval)
  }, [isNewDashboard, editing, refreshSec, load])

  const handleRefresh = async () => {
    setRefreshing(true)
    await load()
    later(() => setRefreshing(false), 500)
  }

  /** Stores the changed dashboard; throws when that failed. */
  const save = async (change: Partial<CustomDashboard>) => {
    if (!dashboard) return
    const sequence = ++saveSequence.current
    // A load that began before the save would bring the old widgets back.
    requestSequence.current += 1
    const saved = await api.put<CustomDashboard | undefined>(`/dashboards/${id}`, { ...dashboard, ...change })
    if (sequence !== saveSequence.current) return
    setDashboard({ ...dashboard, ...change, ...(saved?.widgets ? saved : {}) })
    setSaveError('')
  }

  const saveWidgets = async (widgets: WidgetConfig[]) => {
    setSaving(true)
    try {
      await save({ widgets })
    } catch (err) {
      setSaveError(message(err, 'Failed to save the dashboard'))
    } finally {
      setSaving(false)
    }
  }

  const moveWidget = (from: number, to: number) => {
    if (!dashboard) return
    const widgets = [...dashboard.widgets]
    widgets.splice(to, 0, ...widgets.splice(from, 1))
    return saveWidgets(widgets)
  }

  const handleCreate = async (settings: DashboardSettings) => {
    const sequence = ++saveSequence.current
    setSaving(true)
    setSaveError('')
    try {
      const created = await api.post<CustomDashboard>('/dashboards', settings)
      if (sequence === saveSequence.current) navigate(`/dashboards/${created.id}`)
    } catch (err) {
      if (sequence === saveSequence.current) setSaveError(message(err, 'Failed to create the dashboard'))
    } finally {
      if (sequence === saveSequence.current) setSaving(false)
    }
  }

  const handleSaveSettings = async (settings: DashboardSettings) => {
    setSaving(true)
    setSaveError('')
    try {
      await save(settings)
      setForm('')
    } catch (err) {
      setSaveError(message(err, 'Failed to save the dashboard'))
    } finally {
      setSaving(false)
    }
  }

  const back = (
    <button onClick={() => navigate('/dashboards')} className="text-gray-400 hover:text-amber-400 transition-colors" aria-label="Back to dashboards">
      <ArrowLeft className="w-5 h-5" />
    </button>
  )

  if (isNewDashboard) {
    return (
      <div className="space-y-6 animate-fade-in max-w-3xl">
        <div className="flex items-center gap-4">
          {back}
          <div>
            <h1 className="text-3xl font-cinzel font-bold gradient-gold-shine tracking-wider">New Dashboard</h1>
            <p className="text-gray-400 mt-1">Create a custom view for the metrics you watch most.</p>
          </div>
        </div>
        <DashboardForm saving={saving} error={saveError} onSubmit={handleCreate} onCancel={() => navigate('/dashboards')} />
      </div>
    )
  }

  if (loading) {
    return (
      <div className="flex items-center justify-center h-64" role="status" aria-label="Loading dashboard">
        <div className="w-8 h-8 border-2 border-amber-500/30 border-t-amber-500 rounded-full animate-spin" />
      </div>
    )
  }

  if (!dashboard) {
    return (
      <div className="text-center py-16">
        <h1 className="text-2xl font-bold text-white mb-2">{/not found/i.test(loadError) ? 'Dashboard Not Found' : 'Could Not Load the Dashboard'}</h1>
        <p role="alert" className="text-gray-400 mb-4">{loadError}</p>
        <div className="flex justify-center gap-6">
          <button onClick={handleRefresh} className="text-amber-400 hover:text-amber-300">Try Again</button>
          <button onClick={() => navigate('/dashboards')} className="text-amber-400 hover:text-amber-300">Back to Dashboards</button>
        </div>
      </div>
    )
  }

  const editButton = 'text-gray-500 hover:text-amber-400 transition-colors disabled:opacity-30 disabled:hover:text-gray-500 p-1'
  const editedWidget = typeof form === 'object' ? dashboard.widgets.find((w) => w.id === form.widget) : undefined

  return (
    <div className="space-y-6 animate-fade-in">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div className="flex items-center gap-4 min-w-0">
          {back}
          <div className="min-w-0">
            <h1 className="text-3xl font-cinzel font-bold gradient-gold-shine tracking-wider break-words">{dashboard.name}</h1>
            {dashboard.description && <p className="text-gray-400 mt-1">{dashboard.description}</p>}
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <button
            onClick={handleRefresh}
            className="p-2 bg-[#D4AF37]/10 hover:bg-[#D4AF37]/20 text-[#D4AF37] rounded-lg border border-[#D4AF37]/30 transition-all"
            aria-label="Refresh dashboard"
          >
            <RefreshCw className={`w-4 h-4 ${refreshing ? 'animate-spin' : ''}`} />
          </button>
          <button
            onClick={() => { setEditing(!editing); setForm('') }}
            hidden={!can('settings:write')}
            className={`px-3 py-2 rounded-lg border text-sm font-medium transition-all ${
              editing
                ? 'bg-amber-500/20 border-amber-500/40 text-amber-400'
                : 'bg-gray-800/50 border-gray-700/50 text-gray-400 hover:text-white'
            }`}
          >
            {editing ? 'Done Editing' : 'Edit'}
          </button>
          {editing && (
            <>
              <button onClick={() => setForm(form === 'settings' ? '' : 'settings')} className="flex items-center gap-1 px-3 py-2 bg-gray-800/50 border border-gray-700/50 text-gray-400 rounded-lg text-sm font-medium hover:text-white transition-all">
                <Settings className="w-4 h-4" />
                Settings
              </button>
              <button onClick={() => setForm(form === 'add' ? '' : 'add')} className="flex items-center gap-1 px-3 py-2 bg-amber-500/20 border border-amber-500/40 text-amber-400 rounded-lg text-sm font-medium hover:bg-amber-500/30 transition-all">
                <Plus className="w-4 h-4" />
                Add Widget
              </button>
            </>
          )}
        </div>
      </div>

      {loadError && <p role="alert" className="text-sm text-rose-400">Could not refresh: {loadError}</p>}
      {saveError && form !== 'settings' && <p role="alert" className="text-sm text-rose-400">Could not save: {saveError}</p>}

      {form === 'settings' && (
        <DashboardForm dashboard={dashboard} saving={saving} error={saveError} onSubmit={handleSaveSettings} onCancel={() => { setForm(''); setSaveError('') }} />
      )}
      {form === 'add' && (
        <WidgetForm
          onCancel={() => setForm('')}
          onSave={async (widget) => {
            await save({ widgets: [...dashboard.widgets, { ...widget, id: `w_${Date.now()}` }] })
            setForm('')
          }}
        />
      )}
      {editedWidget && (
        <WidgetForm
          key={editedWidget.id}
          widget={editedWidget}
          onCancel={() => setForm('')}
          onSave={async (widget) => {
            await save({ widgets: dashboard.widgets.map((w) => (w.id === editedWidget.id ? { ...widget, id: w.id } : w)) })
            setForm('')
          }}
        />
      )}

      {dashboard.widgets.length === 0 ? (
        form !== 'add' && (
          <div className="text-center py-16 bg-gray-900/50 rounded-2xl border border-gray-700/50">
            <p className="text-gray-400 mb-4">No widgets yet</p>
            {can('settings:write') && (
              <button
                onClick={() => { setEditing(true); setForm('add') }}
                className="px-4 py-2 bg-amber-500/20 border border-amber-500/40 text-amber-400 rounded-lg text-sm font-medium"
              >
                Add Your First Widget
              </button>
            )}
          </div>
        )
      ) : (
        <div className="grid grid-cols-1 md:grid-cols-12 gap-4">
          {dashboard.widgets.map((widget, index) => {
            const View = widgetViews[widget.type]
            return (
              <section
                key={widget.id}
                aria-label={widget.title}
                className={`min-w-0 bg-gradient-to-br from-gray-900 to-gray-800/50 border border-gray-700/50 rounded-2xl p-4 flex flex-col ${spans[Math.min(12, Math.max(1, widget.grid.width || 6))]}`}
              >
                <div className="flex flex-wrap items-start justify-between gap-2 mb-2">
                  <h2 className="text-sm font-medium text-gray-400 min-w-0 break-words">{widget.title}</h2>
                  {editing && (
                    <div className="flex items-center">
                      <button onClick={() => moveWidget(index, index - 1)} disabled={saving || index === 0} className={editButton} aria-label={`Move ${widget.title} earlier`}><ChevronLeft className="w-4 h-4" /></button>
                      <button onClick={() => moveWidget(index, index + 1)} disabled={saving || index === dashboard.widgets.length - 1} className={editButton} aria-label={`Move ${widget.title} later`}><ChevronRight className="w-4 h-4" /></button>
                      <button onClick={() => { setForm({ widget: widget.id }); window.scrollTo?.({ top: 0, behavior: 'smooth' }) }} disabled={saving} className={editButton} aria-label={`Edit ${widget.title}`}><Pencil className="w-3.5 h-3.5" /></button>
                      <button onClick={() => saveWidgets(dashboard.widgets.filter((w) => w.id !== widget.id))} disabled={saving} className={`${editButton} hover:text-red-400`} aria-label={`Delete ${widget.title}`}><Trash2 className="w-3.5 h-3.5" /></button>
                    </div>
                  )}
                </div>
                <div style={{ height: `${Math.min(8, Math.max(1, widget.grid.height || 3)) * 80 - 40}px` }}>
                  {View ? <View widget={widget} dashboardId={id!} refreshKey={refreshKey} /> : <p className="text-gray-500 text-sm">Unknown widget type</p>}
                </div>
              </section>
            )
          })}
        </div>
      )}
    </div>
  )
}
