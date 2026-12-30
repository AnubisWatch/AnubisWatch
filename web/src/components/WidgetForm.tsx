import { useEffect, useState } from 'react'
import type { Soul, WidgetConfig } from '../api/client'
import { fetchAllPages } from '../api/pagination'
import { displayLabels, measureOf, measures, periods, shownQuery, sizes } from '../utils/dashboardWidgets'

const field = 'w-full bg-gray-800 border border-gray-700 rounded-lg px-3 py-2 text-white text-sm'
const caption = 'text-xs text-gray-400 block mb-1'

/** Adds a widget, or edits the given one. onSave rejects when saving failed. */
export function WidgetForm({ widget, onSave, onCancel }: {
  widget?: WidgetConfig
  onSave: (widget: Omit<WidgetConfig, 'id'>) => Promise<void>
  onCancel: () => void
}) {
  const initial = widget && measureOf(widget)
  const query = widget && shownQuery(widget)
  const [title, setTitle] = useState(widget?.title ?? '')
  const [measureName, setMeasureName] = useState(initial?.value ?? measures[0].value)
  const measure = measures.find((m) => m.value === measureName) ?? measures[0]
  const displays = Object.keys(measure.displays) as WidgetConfig['type'][]
  const [type, setType] = useState<WidgetConfig['type']>(initial && widget ? widget.type : displays[0])
  const [period, setPeriod] = useState(query?.time_range || '24h')
  const [soulId, setSoulId] = useState(query?.filters?.soul_id ?? '')
  const [souls, setSouls] = useState<Pick<Soul, 'id' | 'name'>[]>([])
  const storedSize = widget && sizes.find((s) => s.width === widget.grid.width && s.height === widget.grid.height)
  const [size, setSize] = useState(widget ? storedSize?.value ?? 'keep' : 'medium')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    let active = true
    fetchAllPages<Soul>('/souls').then(
      (page) => { if (active) setSouls(page.data ?? []) },
      () => { if (active) setError('The list of monitors could not be loaded.') },
    )
    return () => { active = false }
  }, [])

  const changeMeasure = (value: string) => {
    setMeasureName(value)
    const next = measures.find((m) => m.value === value) ?? measures[0]
    if (!next.displays[type]) setType(Object.keys(next.displays)[0] as WidgetConfig['type'])
  }

  const monitorName = souls.find((soul) => soul.id === soulId)?.name
  const suggestion = measure.perMonitor && monitorName ? `${measure.label}: ${monitorName}` : measure.label

  const handleSubmit = async (event: React.FormEvent) => {
    event.preventDefault()
    const own = measure.displays[type]
    if (!own) return
    const chosen = sizes.find((s) => s.value === size)
    setSaving(true)
    setError('')
    try {
      await onSave({
        title: title.trim() || suggestion,
        type,
        grid: chosen ? { x: 0, y: 0, width: chosen.width, height: chosen.height } : widget?.grid ?? { x: 0, y: 0, width: 6, height: 3 },
        query: {
          ...own,
          time_range: measure.period ? period : '24h',
          ...(measure.perMonitor && soulId ? { filters: { soul_id: soulId } } : {}),
        },
        ...(widget?.thresholds ? { thresholds: widget.thresholds } : {}),
      })
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save the widget')
      setSaving(false)
    }
  }

  return (
    <form onSubmit={handleSubmit} aria-label={widget ? 'Edit widget' : 'Add widget'} className="bg-gray-900/80 border border-amber-500/30 rounded-2xl p-6 space-y-4">
      <h2 className="text-lg font-semibold text-white">{widget ? 'Edit Widget' : 'Add Widget'}</h2>
      {widget && !initial && (
        <p className="text-sm text-amber-400">This widget was not made with this form. Saving replaces what it shows.</p>
      )}
      <div className="grid grid-cols-1 sm:grid-cols-2 md:grid-cols-3 gap-4">
        <div>
          <label htmlFor="widget-measure" className={caption}>Show</label>
          <select id="widget-measure" value={measureName} onChange={(e) => changeMeasure(e.target.value)} className={field}>
            {measures.map((m) => <option key={m.value} value={m.value}>{m.label}</option>)}
          </select>
        </div>
        <div>
          <label htmlFor="widget-type" className={caption}>As</label>
          <select id="widget-type" value={type} disabled={displays.length < 2} onChange={(e) => setType(e.target.value as WidgetConfig['type'])} className={`${field} disabled:opacity-60`}>
            {displays.map((display) => <option key={display} value={display}>{displayLabels[display]}</option>)}
          </select>
        </div>
        {measure.perMonitor && (
          <div>
            <label htmlFor="widget-monitor" className={caption}>Monitor</label>
            <select id="widget-monitor" value={soulId} onChange={(e) => setSoulId(e.target.value)} className={field}>
              <option value="">All monitors</option>
              {soulId && !monitorName && <option value={soulId}>{souls.length > 0 ? 'Deleted monitor' : 'Loading…'}</option>}
              {souls.map((soul) => <option key={soul.id} value={soul.id}>{soul.name}</option>)}
            </select>
          </div>
        )}
        {measure.period && (
          <div>
            <label htmlFor="widget-period" className={caption}>Period</label>
            <select id="widget-period" value={period} onChange={(e) => setPeriod(e.target.value)} className={field}>
              {!periods.some((p) => p.value === period) && <option value={period}>{period}</option>}
              {periods.map((p) => <option key={p.value} value={p.value}>{p.label}</option>)}
            </select>
          </div>
        )}
        <div>
          <label htmlFor="widget-size" className={caption}>Size</label>
          <select id="widget-size" value={size} onChange={(e) => setSize(e.target.value)} className={field}>
            {size === 'keep' && <option value="keep">Unchanged</option>}
            {sizes.map((s) => <option key={s.value} value={s.value}>{s.label}</option>)}
          </select>
        </div>
        <div>
          <label htmlFor="widget-title" className={caption}>Title</label>
          <input id="widget-title" value={title} onChange={(e) => setTitle(e.target.value)} className={field} placeholder={suggestion} />
        </div>
      </div>
      {error && <p role="alert" className="text-sm text-rose-400">{error}</p>}
      <div className="flex gap-2">
        <button type="submit" disabled={saving} className="px-4 py-2 bg-amber-500/20 border border-amber-500/40 text-amber-400 rounded-lg text-sm font-medium hover:bg-amber-500/30 transition-all disabled:opacity-60">
          {saving ? 'Saving...' : widget ? 'Save Widget' : 'Add Widget'}
        </button>
        <button type="button" onClick={onCancel} className="px-4 py-2 bg-gray-800 border border-gray-700 text-gray-400 rounded-lg text-sm hover:text-white transition-all">
          Cancel
        </button>
      </div>
    </form>
  )
}
