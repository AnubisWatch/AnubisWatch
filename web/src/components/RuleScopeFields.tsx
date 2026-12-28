import { useEffect, useState } from 'react'
import type { Journey, Soul } from '../api/client'
import { fetchAllArrayPages, fetchAllPages } from '../api/pagination'
import { splitList, type RuleScopeForm, type RuleScopeType } from '../utils/ruleScope'
import { soulTypeOptions } from '../utils/soulForm'

const field = 'w-full bg-gray-950 border border-gray-700/50 rounded-xl px-4 py-3 text-white placeholder:text-gray-500 focus:outline-none focus:border-amber-500/50'
const typeOptions = [...soulTypeOptions, { value: 'journey', label: 'Journey' }]

interface Monitor { id: string; name: string; type: string; tags?: string[] }

const toggled = (list: string[], value: string) => list.includes(value) ? list.filter((v) => v !== value) : [...list, value]

/** Which monitors an alert rule covers. */
export function RuleScopeFields({ scope, onChange }: { scope: RuleScopeForm; onChange: (scope: RuleScopeForm) => void }) {
  const [monitors, setMonitors] = useState<Monitor[] | null>(null)
  const [failed, setFailed] = useState(false)
  const needed = scope.type === 'specific' || scope.type === 'tag'

  useEffect(() => {
    if (!needed) return
    let active = true
    setFailed(false)
    // The server matches journeys by the same IDs as monitors.
    Promise.all([fetchAllPages<Soul>('/souls'), fetchAllArrayPages<Journey>('/journeys')]).then(
      ([souls, journeys]) => {
        if (active) setMonitors([...(souls.data ?? []), ...journeys.map((j) => ({ id: j.id, name: j.name, type: 'journey' }))])
      },
      () => { if (active) setFailed(true) },
    )
    return () => { active = false }
  }, [needed])

  const deleted = monitors ? scope.soulIds.filter((id) => !monitors.some((m) => m.id === id)) : []
  const tagsInUse = [...new Set((monitors ?? []).flatMap((m) => m.tags ?? []))].sort()
  const box = (key: string, name: string, note: string, checked: boolean, change: () => void) => (
    <label key={key} className="flex items-center gap-3 cursor-pointer">
      <input type="checkbox" checked={checked} onChange={change} className="w-4 h-4 shrink-0 rounded border-gray-600 bg-gray-800 text-amber-500 focus:ring-amber-500" />
      <span className="min-w-0 text-sm text-gray-300 [overflow-wrap:anywhere]">{name}</span>
      {note && <span className="text-xs text-gray-500">{note}</span>}
    </label>
  )

  return (
    <div className="space-y-3">
      <div>
        <label htmlFor="rule-scope" className="block text-sm font-medium text-gray-300 mb-2">Applies to</label>
        <select id="rule-scope" value={scope.type} onChange={(e) => onChange({ ...scope, type: e.target.value as RuleScopeType })} className={field}>
          <option value="all">All monitors</option>
          <option value="specific">Chosen monitors</option>
          <option value="tag">Monitors with a tag</option>
          <option value="type">Monitors of a type</option>
        </select>
      </div>

      {needed && failed && <p role="alert" className="text-sm text-rose-400">The list of monitors could not be loaded.</p>}

      {scope.type === 'specific' && !failed && (
        <div role="group" aria-label="Chosen monitors" className="space-y-2 max-h-48 overflow-y-auto">
          {monitors === null ? <p className="text-sm text-gray-500">Loading monitors…</p>
            : monitors.length + deleted.length === 0 && <p className="text-sm text-gray-500">No monitors yet.</p>}
          {monitors?.map((m) => box(m.id, m.name, m.type, scope.soulIds.includes(m.id), () => onChange({ ...scope, soulIds: toggled(scope.soulIds, m.id) })))}
          {deleted.map((id) => box(id, id, 'deleted', true, () => onChange({ ...scope, soulIds: toggled(scope.soulIds, id) })))}
        </div>
      )}

      {scope.type === 'tag' && (
        <div>
          <label htmlFor="rule-scope-tags" className="block text-sm font-medium text-gray-300 mb-2">Tags</label>
          <input id="rule-scope-tags" type="text" value={scope.tags} onChange={(e) => onChange({ ...scope, tags: e.target.value })} placeholder="production, shop" className={field} />
          <p className="mt-2 text-xs text-gray-500">
            Separated by commas; a monitor with any of them is covered.{tagsInUse.length > 0 && ` In use: ${tagsInUse.join(', ')}.`}
          </p>
          {tagsInUse.length > 0 && splitList(scope.tags).some((tag) => !tagsInUse.includes(tag)) && (
            <p className="mt-1 text-xs text-amber-400">No monitor has the tag {splitList(scope.tags).filter((tag) => !tagsInUse.includes(tag)).join(', ')}.</p>
          )}
        </div>
      )}

      {scope.type === 'type' && (
        <div role="group" aria-label="Monitor types" className="grid grid-cols-2 gap-2">
          {typeOptions.map((option) => box(option.value, option.label, '', scope.soulTypes.includes(option.value), () => onChange({ ...scope, soulTypes: toggled(scope.soulTypes, option.value) })))}
        </div>
      )}
    </div>
  )
}
