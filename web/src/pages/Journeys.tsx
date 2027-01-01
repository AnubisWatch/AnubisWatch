import { ConfigFileBadge } from '../components/ConfigFileBadge'
import { useState, useEffect, useCallback, useRef } from 'react'
import {
 Route,
 Plus,
 Play,
 Pause,
 Edit,
 Trash2,
  CheckCircle2,
  XCircle,
  Clock,
  Footprints,
  Search,
  Filter,
  ChevronDown,
  RefreshCw,
  TrendingUp,
  AlertCircle,
  Timer,
  Activity,
  Loader2,
  X
} from 'lucide-react'
import { ConfirmDialog } from '../components/ConfirmDialog'
import { api, type Journey, type JourneyRun } from '../api/client'
import { fetchAllArrayPages } from '../api/pagination'
import { useCan } from '../utils/permissions'
import { formatDateTime, formatTime, useDisplayTimeZone } from '../utils/date'
import { describeApiError } from '../utils/quota'
import { PageHeader } from '../components/PageHeader'

// What the form sends: the journey minus server-assigned fields, with the
// edited steps (stored step fields kept, see stepBase) and the list
// statistics of the journey being edited carried along as before.
type JourneyPayload = Omit<Journey, 'id' | 'workspace_id' | 'created_at' | 'updated_at' | 'variables' | 'steps'> & {
  variables?: Journey['variables']
  steps: Array<Record<string, unknown>>
}

interface JourneyStepForm {
  name: string
  type: string
  target: string
  timeout: number
  assertions: AssertionForm[]
  // HTTP steps only.
  method: string
  headers: HeaderForm[]
  body: string
  followRedirects: boolean
  extract: ExtractForm[]
  // The stored step, so fields the form does not edit (valid_status, other
  // protocols' settings, …) survive a save.
  original?: Record<string, unknown>
}

interface HeaderForm {
  name: string
  value: string
}

// A value read from the step's response, used by later steps as ${name}.
interface ExtractForm {
  name: string
  from: string
  path: string
  regex: string
}

interface AssertionForm {
  type: string
  target: string
  operator: string
  expected: string
}

const stepProtocolKeys = ['http', 'tcp', 'udp', 'dns', 'tls'] as const

// stepBase is the stored step minus the form-only field, and minus its
// protocol block when the form changed the step type.
function stepBase(step: JourneyStepForm): Record<string, unknown> {
  const base: Record<string, unknown> = { ...(step.original ?? {}) }
  if (base.type !== step.type) {
    for (const key of stepProtocolKeys) delete base[key]
  }
  delete base.original
  return base
}

const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === 'object' && value !== null && !Array.isArray(value)

// httpFields reads the form's HTTP fields from a stored step.
function httpFields(step: Record<string, unknown>): Pick<JourneyStepForm, 'method' | 'headers' | 'body' | 'followRedirects' | 'extract'> {
  const http = isRecord(step.http) ? step.http : {}
  const text = (value: unknown) => (typeof value === 'string' ? value : '')
  return {
    method: text(http.method) || 'GET',
    headers: Object.entries(isRecord(http.headers) ? http.headers : {}).map(([name, value]) => ({ name, value: text(value) })),
    body: text(http.body),
    followRedirects: http.follow_redirects === true,
    extract: Object.entries(isRecord(step.extract) ? step.extract : {}).map(([name, rule]) => {
      const r = isRecord(rule) ? rule : {}
      return { name, from: text(r.from) || 'body', path: text(r.path), regex: text(r.regex) }
    }),
  }
}

// httpPayload is what an HTTP step sends besides its common fields.
function httpPayload(step: JourneyStepForm, base: Record<string, unknown>): Record<string, unknown> {
  if (step.type !== 'http') return {}
  const stored = isRecord(base.http) ? base.http : {}
  const extract = Object.fromEntries(step.extract.filter(e => e.name.trim()).map(e => [
    e.name.trim(),
    { from: e.from, path: e.path.trim(), ...(e.regex ? { regex: e.regex } : {}) },
  ]))
  return {
    http: {
      ...stored,
      method: step.method,
      headers: Object.fromEntries(step.headers.filter(h => h.name.trim()).map(h => [h.name.trim(), h.value])),
      body: step.body,
      follow_redirects: step.followRedirects,
    },
    ...(base.extract || Object.keys(extract).length > 0 ? { extract } : {}),
  }
}

// formProblem says what keeps the journey from being saved, or ''.
function formProblem(steps: JourneyStepForm[]): string {
  for (const [i, step] of steps.entries()) {
    if (!step.target.trim()) return `Step ${i + 1} needs a target.`
    for (const a of step.assertions) {
      if (a.type === 'json_path' && !a.target.trim()) return `Step ${i + 1}: enter which JSON value to check, such as data.status.`
      if (a.type === 'header' && !a.target.trim()) return `Step ${i + 1}: enter which response header to check, such as content-type.`
    }
    if (step.type !== 'http') continue
    for (const e of step.extract) {
      if (!/^\w+$/.test(e.name.trim())) return `Step ${i + 1}: name the saved value with letters, digits and _, such as token.`
      if (!e.path.trim() && !e.regex) return `Step ${i + 1}: enter where ${e.name} is found in the response.`
    }
  }
  return ''
}

interface JourneyRunModalProps {
  journeyId: string
  journeyName: string
  onClose: () => void
}

function JourneyRunModal({ journeyId, journeyName, onClose }: JourneyRunModalProps) {
  const [runs, setRuns] = useState<JourneyRun[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  const fetchRuns = useCallback(async () => {
    setLoading(true)
    try {
      const result = await api.get<JourneyRun[]>(`/journeys/${journeyId}/runs`)
      setRuns(result || [])
      setError(null)
    } catch (err) {
      if (err instanceof Error && err.message.includes('404')) {
        setRuns([])
        setError(null)
      } else {
        setError(err instanceof Error ? err.message : 'Failed to load runs')
      }
    } finally {
      setLoading(false)
    }
  }, [journeyId])

  useEffect(() => {
    fetchRuns()
  }, [fetchRuns])

  const formatDate = (timestamp: number) => {
    return formatDateTime(timestamp)
  }

  const formatDuration = (ms: number) => {
    if (ms < 1000) return `${ms}ms`
    return `${(ms / 1000).toFixed(2)}s`
  }

  const getStatusColor = (status: string) => {
    switch (status) {
      case 'alive': return 'bg-emerald-500'
      case 'dead': return 'bg-rose-500'
      case 'degraded': return 'bg-amber-500'
      default: return 'bg-gray-500'
    }
  }

  const getStatusTextColor = (status: string) => {
    switch (status) {
      case 'alive': return 'text-emerald-400'
      case 'dead': return 'text-rose-400'
      case 'degraded': return 'text-amber-400'
      default: return 'text-gray-400'
    }
  }

  return (
    <div className="fixed inset-0 bg-black/50 backdrop-blur-sm flex items-center justify-center z-50" onClick={onClose}>
      <div className="bg-gray-900 border border-gray-700 rounded-2xl w-full max-w-3xl max-h-[80vh] overflow-hidden" onClick={e => e.stopPropagation()}>
        <div className="p-6 border-b border-gray-700 flex items-center justify-between">
          <div>
            <h2 className="text-xl font-semibold text-white">Run History: {journeyName}</h2>
            <p className="text-sm text-gray-400 mt-1">Recent runs of this journey</p>
          </div>
          <button onClick={onClose} aria-label="Close run history" className="p-2 text-gray-400 hover:text-white hover:bg-gray-800 rounded-lg">
            <X className="w-5 h-5" />
          </button>
        </div>

        <div className="p-6 overflow-y-auto max-h-[calc(80vh-80px)]">
          {loading ? (
            <div className="flex justify-center py-12">
              <div className="w-8 h-8 border-2 border-amber-500/30 border-t-amber-500 rounded-full animate-spin" />
            </div>
          ) : error ? (
            <div className="text-center py-12">
              <AlertCircle className="w-12 h-12 text-rose-500 mx-auto mb-4" />
              <p className="text-rose-400">{error}</p>
              <button onClick={fetchRuns} className="mt-4 px-4 py-2 bg-amber-600 hover:bg-amber-500 text-white rounded-lg">
                Try Again
              </button>
            </div>
          ) : runs.length === 0 ? (
            <div className="text-center py-12">
              <Clock className="w-12 h-12 text-gray-600 mx-auto mb-4" />
              <p className="text-gray-400">This journey has not run yet</p>
            </div>
          ) : (
            <div className="space-y-4">
              {runs.map((run) => (
                <div key={run.id} className="bg-gray-800/50 border border-gray-700 rounded-xl p-4">
                  <div className="flex items-center justify-between mb-3">
                    <div className="flex items-center gap-3">
                      <div className={`w-3 h-3 rounded-full ${getStatusColor(run.status)}`} />
                      <span className={`font-medium ${getStatusTextColor(run.status)}`}>
                        {run.status === 'alive' ? 'Passed' : run.status === 'dead' ? 'Failed' : run.status}
                      </span>
                    </div>
                    <div className="flex items-center gap-4 text-sm text-gray-400">
                      <span>{formatDate(run.started_at)}</span>
                      <span className="font-mono">{formatDuration(run.duration)}</span>
                    </div>
                  </div>
                  {run.steps && run.steps.length > 0 && (
                    <div className="pl-6 border-l-2 border-gray-700 space-y-2">
                      {run.steps.map((step, idx) => (
                        <div key={idx} className="text-sm">
                          <div className="flex items-center gap-3">
                            <div className={`w-2 h-2 shrink-0 rounded-full ${getStatusColor(step.status)}`} />
                            <span className="text-gray-300">{step.name || `Step ${step.step_index + 1}`}</span>
                            <span className="text-gray-500 ml-auto">{formatDuration(step.duration)}</span>
                          </div>
                          {step.status !== 'alive' && step.message && (
                            <p className={`ml-5 mt-1 break-words ${getStatusTextColor(step.status)}`}>{step.message}</p>
                          )}
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  )
}

const CHECK_TYPES = ['http', 'tcp', 'dns', 'tls', 'grpc', 'websocket', 'smtp', 'icmp']
const HTTP_METHODS = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD', 'OPTIONS']
const ASSERTION_TYPES: Record<string, string> = {
  status_code: 'Status code',
  body_contains: 'Body',
  json_path: 'JSON value',
  header: 'Header',
  response_time: 'Response time (ms)',
}
const COMPARISONS = { equals: 'is', not_equals: 'is not', contains: 'contains', not_contains: 'does not contain', greater_than: 'is above', less_than: 'is below' }

// The operators that make sense for an assertion, plus the stored one.
function assertionOperators(type: string, current: string): string[] {
  const all = Object.keys(COMPARISONS)
  const fitting = type === 'body_contains' ? ['contains', 'not_contains']
    : type === 'status_code' || type === 'response_time' ? ['equals', 'not_equals', 'greater_than', 'less_than'] : all
  return fitting.includes(current) ? fitting : [...fitting, current]
}

// What an assertion of a newly chosen type starts with.
const ASSERTION_STARTS: Record<string, Pick<AssertionForm, 'operator' | 'expected'>> = {
  status_code: { operator: 'equals', expected: '200' },
  response_time: { operator: 'less_than', expected: '2000' },
  body_contains: { operator: 'contains', expected: '' },
}

const smallField = 'bg-gray-900 border border-gray-700/50 rounded px-2 py-1.5 text-xs text-white placeholder:text-gray-500 focus:outline-none focus:border-amber-500/50'

// Custom hook for journeys since it's not in the main hooks file yet
function useJourneys() {
  const [journeys, setJourneys] = useState<Journey[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  const fetchJourneys = useCallback(async () => {
    setLoading(true)
    try {
      const result = await fetchAllArrayPages<Journey>('/journeys')
      setJourneys(result)
      setError(null)
    } catch (err) {
      // If endpoint doesn't exist yet, just show empty state
      if (err instanceof Error && err.message.includes('404')) {
        setJourneys([])
        setError(null)
      } else {
        setError(err instanceof Error ? err.message : 'Unknown error')
      }
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    fetchJourneys()
  }, [fetchJourneys])

  const createJourney = async (journey: JourneyPayload) => {
    const result = await api.post<Journey>('/journeys', journey)
    await fetchJourneys()
    return result
  }

  const updateJourney = async (id: string, journey: Partial<JourneyPayload>) => {
    const result = await api.put<Journey>(`/journeys/${id}`, journey)
    await fetchJourneys()
    return result
  }

  const deleteJourney = async (id: string) => {
    await api.delete(`/journeys/${id}`)
    await fetchJourneys()
  }

  const runJourney = async (id: string) => {
    return api.post<{ status: string; duration: number }>(`/journeys/${id}/run`)
  }

  return {
    journeys,
    loading,
    error,
    refetch: fetchJourneys,
    createJourney,
    updateJourney,
    deleteJourney,
    runJourney
  }
}

export function Journeys() {
  // Dates follow Settings → Timezone; re-render when it changes.
  useDisplayTimeZone()
  const can = useCan()
  const [search, setSearch] = useState('')
  const [filter, setFilter] = useState('all')
  const [showCreateModal, setShowCreateModal] = useState(false)
  const [runningId, setRunningId] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const saveGeneration = useRef(0)
  useEffect(() => () => { saveGeneration.current += 1 }, [])
  const [editingJourney, setEditingJourney] = useState<Journey | null>(null)
  const [selectedJourneyForRuns, setSelectedJourneyForRuns] = useState<Journey | null>(null)

  // Create form state
  const [formName, setFormName] = useState('')
  const [formDescription, setFormDescription] = useState('')
  const [formInterval, setFormInterval] = useState(60)
  const [formTimeout, setFormTimeout] = useState(30)
  const [formContinueOnFailure, setFormContinueOnFailure] = useState(false)
  const [formSteps, setFormSteps] = useState<JourneyStepForm[]>([])
  const [formError, setFormError] = useState('')

  const {
    journeys,
    loading,
    error,
    refetch,
    createJourney,
    deleteJourney,
    updateJourney,
    runJourney
  } = useJourneys()

  const resetForm = () => {
    saveGeneration.current += 1
    setFormName('')
    setFormDescription('')
    setFormInterval(60)
    setFormTimeout(30)
    setFormContinueOnFailure(false)
    setFormSteps([])
    setFormError('')
    setEditingJourney(null)
    setSaving(false)
  }

  const handleOpenCreateModal = () => {
    resetForm()
    setShowCreateModal(true)
  }

  const handleOpenEditModal = (journey: Journey) => {
    saveGeneration.current += 1
    setFormError('')
    setEditingJourney(journey)
    setFormName(journey.name)
    setFormDescription(journey.description || '')
    setFormInterval(journey.weight || 60)
    setFormTimeout(journey.timeout || 30)
    setFormContinueOnFailure(Boolean(journey.continue_on_failure))
    setFormSteps((journey.steps || []).map(step => ({
      name: step.name || '',
      type: step.type || 'http',
      target: step.target || '',
      timeout: step.timeout || 10,
      ...httpFields(step as unknown as Record<string, unknown>),
      original: step as unknown as Record<string, unknown>,
      assertions: (step.assertions || []).map(assertion => ({
        type: assertion.type || 'status_code',
        target: assertion.target || '',
        // A stored body assertion with any other operator has always meant "contains".
        operator: assertion.type === 'body_contains' && assertion.operator !== 'not_contains' ? 'contains' : assertion.operator || 'equals',
        expected: assertion.expected || '',
      })),
    })))
    setSaving(false)
    setShowCreateModal(true)
  }

  const addStep = () => {
    setFormSteps([...formSteps, {
      name: '',
      type: 'http',
      target: '',
      timeout: 10,
      method: 'GET',
      headers: [],
      body: '',
      followRedirects: false,
      extract: [],
      assertions: [{ type: 'status_code', target: '', operator: 'equals', expected: '200' }]
    }])
  }

  const removeStep = (index: number) => {
    setFormSteps(formSteps.filter((_, i) => i !== index))
  }

  const updateStep = (index: number, field: keyof JourneyStepForm, value: unknown) => {
    const updated = [...formSteps]
    updated[index] = { ...updated[index], [field]: value }
    setFormSteps(updated)
  }

  const addAssertion = (stepIndex: number) => {
    const updated = [...formSteps]
    updated[stepIndex].assertions.push({ type: 'status_code', target: '', operator: 'equals', expected: '200' })
    setFormSteps(updated)
  }

  const removeAssertion = (stepIndex: number, assertionIndex: number) => {
    const updated = [...formSteps]
    updated[stepIndex].assertions = updated[stepIndex].assertions.filter((_, i) => i !== assertionIndex)
    setFormSteps(updated)
  }

  const updateAssertion = (stepIndex: number, assertionIndex: number, change: Partial<AssertionForm>) => {
    const updated = [...formSteps]
    updated[stepIndex].assertions[assertionIndex] = { ...updated[stepIndex].assertions[assertionIndex], ...change }
    setFormSteps(updated)
  }

  const updateHeader = (stepIndex: number, index: number, change: Partial<HeaderForm>) =>
    updateStep(stepIndex, 'headers', formSteps[stepIndex].headers.map((h, i) => (i === index ? { ...h, ...change } : h)))

  const updateExtract = (stepIndex: number, index: number, change: Partial<ExtractForm>) =>
    updateStep(stepIndex, 'extract', formSteps[stepIndex].extract.map((e, i) => (i === index ? { ...e, ...change } : e)))

  const handleSaveJourney = async () => {
    if (!formName.trim()) return
    if (formSteps.length === 0) return
    const problem = formProblem(formSteps)
    setFormError(problem)
    if (problem) return

    const generation = saveGeneration.current
    setSaving(true)
    try {
      const payload: JourneyPayload = {
        name: formName,
        description: formDescription,
        enabled: editingJourney?.enabled ?? true,
        weight: formInterval || 60,
        timeout: formTimeout || 30,
        step_count: formSteps.length,
        last_status: editingJourney?.last_status || 'unknown',
        avg_duration: editingJourney?.avg_duration || 0,
        success_rate: editingJourney?.success_rate ?? 100,
        last_run: editingJourney?.last_run,
        variables: editingJourney?.variables,
        steps: formSteps.map((s, i) => ({
          ...stepBase(s),
          ...httpPayload(s, stepBase(s)),
          name: s.name.trim() || `Step ${i + 1}`,
          type: s.type,
          target: s.target,
          timeout: s.timeout || 10,
          assertions: s.assertions.map(a => ({
            type: a.type,
            target: a.target,
            operator: a.operator,
            expected: a.expected
          }))
        })),
        continue_on_failure: formContinueOnFailure
      }
      if (editingJourney) {
        await updateJourney(editingJourney.id, payload)
      } else {
        await createJourney(payload)
      }
      if (generation !== saveGeneration.current) return
      setShowCreateModal(false)
      resetForm()
    } catch (err) {
      if (generation !== saveGeneration.current) return
      alert('Failed to save journey: ' + describeApiError(err, 'Unknown error'))
    } finally {
      if (generation === saveGeneration.current) setSaving(false)
    }
  }

  const handleRefresh = async () => {
    await refetch()
  }

  // The update replaces the whole journey, so all of it is sent back.
  const handleToggleEnabled = async (journey: Journey) => {
    try {
      await updateJourney(journey.id, { ...journey, enabled: !journey.enabled })
    } catch (err) {
      alert(`Failed to ${journey.enabled ? 'disable' : 'enable'} journey: ` + describeApiError(err, 'Unknown error'))
    }
  }

  const [deletingJourney, setDeletingJourney] = useState<string | null>(null)

  const handleDelete = async (id: string) => {
   setDeletingJourney(id)
  }

  const handleConfirmDelete = async () => {
   if (!deletingJourney) return
   const id = deletingJourney
   setDeletingJourney(null)
   try {
    await deleteJourney(id)
   } catch (err) {
    alert('Failed to delete journey: ' + describeApiError(err, 'Unknown error'))
   }
  }

  const handleRun = async (id: string) => {
    setRunningId(id)
    try {
      await runJourney(id)
      await refetch()
    } catch (err) {
      alert('Journey run failed: ' + (err instanceof Error ? err.message : 'Unknown error'))
    } finally {
      setRunningId(null)
    }
  }

  const filteredJourneys = journeys.filter(journey => {
    const matchesSearch = journey.name.toLowerCase().includes(search.toLowerCase()) ||
                         journey.description?.toLowerCase().includes(search.toLowerCase())
    const matchesFilter = filter === 'all' ||
                         (filter === 'enabled' && journey.enabled) ||
                         (filter === 'disabled' && !journey.enabled) ||
                         (filter === 'issues' && journey.last_status === 'failed')
    return matchesSearch && matchesFilter
  })

  // Before its first run a journey has no success rate.
  const ran = journeys.filter(j => j.last_status !== 'unknown')
  const stats = {
    total: journeys.length,
    active: journeys.filter(j => j.enabled).length,
    disabled: journeys.filter(j => !j.enabled).length,
    issues: journeys.filter(j => j.last_status === 'failed').length,
    totalSteps: journeys.reduce((acc, j) => acc + (j.step_count || 0), 0),
    avgSuccessRate: ran.length > 0
      ? `${Math.round(ran.reduce((acc, j) => acc + j.success_rate, 0) / ran.length)}%`
      : '—'
  }

  const getStatusColor = (status: string) => {
    switch (status) {
      case 'passed': return 'bg-emerald-500'
      case 'failed': return 'bg-rose-500'
      case 'degraded':
      case 'pending': return 'bg-amber-500'
      default: return 'bg-gray-500'
    }
  }

  const getStatusTextColor = (status: string) => {
    switch (status) {
      case 'passed': return 'text-emerald-400'
      case 'failed': return 'text-rose-400'
      case 'degraded':
      case 'pending': return 'text-amber-400'
      default: return 'text-gray-400'
    }
  }

  return (<>
    <div className="space-y-8">
      {/* Header */}
      <PageHeader title="Journeys" lore="Voyages" description="Checks with several steps, such as signing in and placing an order.">
          <button
            onClick={handleRefresh}
            className="p-2.5 bg-gray-800 hover:bg-gray-700 text-gray-300 rounded-xl transition-all"
            aria-label="Refresh journeys"
          >
            <RefreshCw className="w-5 h-5" />
          </button>
          <button
            onClick={handleOpenCreateModal}
            hidden={!can('souls:write')}
            className="flex items-center gap-2 px-4 py-2.5 bg-amber-600 hover:bg-amber-500 text-white rounded-xl transition-all font-medium shadow-lg shadow-amber-600/20"
          >
            <Plus className="w-4 h-4" />
            Create Journey
          </button>
      </PageHeader>

      {loading ? (
        <div className="flex items-center justify-center py-32" role="status" aria-label="Loading journeys">
          <div className="w-10 h-10 border-2 border-amber-500/30 border-t-amber-500 rounded-full animate-spin" />
        </div>
      ) : (
        <>
      {/* Stats */}
      <div className="grid grid-cols-2 lg:grid-cols-6 gap-4">
        <div className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl p-5">
          <div className="flex items-center justify-between">
            <div>
              <p className="text-gray-400 text-sm font-medium">Journeys</p>
              <p className="text-2xl font-bold text-white mt-1">{stats.total}</p>
            </div>
            <div className="w-10 h-10 bg-gray-800 rounded-xl flex items-center justify-center">
              <Route className="w-5 h-5 text-gray-400" />
            </div>
          </div>
        </div>

        <div className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl p-5">
          <div className="flex items-center justify-between">
            <div>
              <p className="text-gray-400 text-sm font-medium">Active</p>
              <p className="text-2xl font-bold text-emerald-400 mt-1">{stats.active}</p>
            </div>
            <div className="w-10 h-10 bg-emerald-500/10 rounded-xl flex items-center justify-center">
              <Play className="w-5 h-5 text-emerald-400" />
            </div>
          </div>
        </div>

        <div className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl p-5">
          <div className="flex items-center justify-between">
            <div>
              <p className="text-gray-400 text-sm font-medium">Failing</p>
              <p className="text-2xl font-bold text-rose-400 mt-1">{stats.issues}</p>
            </div>
            <div className="w-10 h-10 bg-rose-500/10 rounded-xl flex items-center justify-center">
              <AlertCircle className="w-5 h-5 text-rose-400" />
            </div>
          </div>
        </div>

        <div className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl p-5">
          <div className="flex items-center justify-between">
            <div>
              <p className="text-gray-400 text-sm font-medium">Total Steps</p>
              <p className="text-2xl font-bold text-amber-400 mt-1">{stats.totalSteps}</p>
            </div>
            <div className="w-10 h-10 bg-amber-500/10 rounded-xl flex items-center justify-center">
              <Footprints className="w-5 h-5 text-amber-400" />
            </div>
          </div>
        </div>

        <div className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl p-5">
          <div className="flex items-center justify-between">
            <div>
              <p className="text-gray-400 text-sm font-medium">Avg Success</p>
              <p className="text-2xl font-bold text-blue-400 mt-1">{stats.avgSuccessRate}</p>
            </div>
            <div className="w-10 h-10 bg-blue-500/10 rounded-xl flex items-center justify-center">
              <TrendingUp className="w-5 h-5 text-blue-400" />
            </div>
          </div>
        </div>

        <div className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl p-5">
          <div className="flex items-center justify-between">
            <div>
              <p className="text-gray-400 text-sm font-medium">Disabled</p>
              <p className="text-2xl font-bold text-gray-400 mt-1">{stats.disabled}</p>
            </div>
            <div className="w-10 h-10 bg-gray-700 rounded-xl flex items-center justify-center">
              <Pause className="w-5 h-5 text-gray-400" />
            </div>
          </div>
        </div>
      </div>

      {/* Filters */}
      <div className="flex flex-col sm:flex-row items-stretch sm:items-center gap-4">
        <div className="relative flex-1 max-w-md">
          <Search className="absolute left-4 top-1/2 -translate-y-1/2 w-4 h-4 text-gray-500" />
          <input
            type="text"
            placeholder="Search journeys..."
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            className="w-full bg-gray-900 border border-gray-700/50 rounded-xl pl-11 pr-4 py-3 text-sm text-white placeholder:text-gray-500 focus:outline-none focus:border-amber-500/50 transition-colors"
          />
        </div>

        <div className="relative">
          <Filter className="absolute left-3 top-1/2 -translate-y-1/2 w-4 h-4 text-gray-500" />
          <select
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
            className="bg-gray-900 border border-gray-700/50 rounded-xl pl-10 pr-8 py-3 text-sm text-white focus:outline-none focus:border-amber-500/50 appearance-none cursor-pointer"
          >
            <option value="all">All Journeys</option>
            <option value="enabled">Active Only</option>
            <option value="disabled">Disabled Only</option>
            <option value="issues">With Issues</option>
          </select>
          <ChevronDown className="absolute right-3 top-1/2 -translate-y-1/2 w-4 h-4 text-gray-500 pointer-events-none" />
        </div>
      </div>

      {/* Error State */}
      {error && (
        <div className="bg-rose-500/10 border border-rose-500/20 rounded-2xl p-6 text-center">
          <AlertCircle className="w-12 h-12 text-rose-500 mx-auto mb-3" />
          <p className="text-rose-400">{error}</p>
          <button
            onClick={handleRefresh}
            className="mt-4 px-4 py-2 bg-amber-600 hover:bg-amber-500 text-white rounded-lg transition-colors"
          >
            Try Again
          </button>
        </div>
      )}

      {/* Journeys Grid */}
      {!error && filteredJourneys.length > 0 ? (
        <div className="grid grid-cols-1 lg:grid-cols-2 xl:grid-cols-3 gap-5">
          {filteredJourneys.map((journey) => (
            <div
              key={journey.id}
              className="bg-gradient-to-br from-gray-900 to-gray-800/50 border border-gray-700/50 rounded-2xl overflow-hidden hover:border-gray-600 transition-all group"
            >
              <div className="p-5">
                <div className="flex items-start justify-between gap-3 mb-4">
                  <div className="flex items-center gap-3 min-w-0">
                    <div className={`w-12 h-12 shrink-0 rounded-xl flex items-center justify-center ${
                      journey.enabled ? 'bg-amber-500/10' : 'bg-gray-800'
                    }`}>
                      <Route className={`w-6 h-6 ${journey.enabled ? 'text-amber-400' : 'text-gray-500'}`} />
                    </div>
                    <div className="min-w-0">
                      <h3 className="font-semibold text-white break-words">{journey.name}<ConfigFileBadge id={journey.id} changes="fixed" /></h3>
                      <p className="text-sm text-gray-500">{journey.step_count === 1 ? '1 step' : `${journey.step_count || 0} steps`}</p>
                    </div>
                  </div>
                  <span className={`px-2.5 py-1 rounded-lg text-xs font-semibold ${
                    journey.enabled ? 'bg-emerald-500/10 text-emerald-400' : 'bg-gray-800 text-gray-500'
                  }`}>
                    {journey.enabled ? 'Active' : 'Disabled'}
                  </span>
                </div>

                {journey.description && (
                  <p className="text-sm text-gray-400 mb-4 line-clamp-2">{journey.description}</p>
                )}

                <div className="grid grid-cols-2 gap-3 mb-4">
                  <div className="bg-gray-800/50 rounded-xl p-3">
                    <div className="flex items-center gap-2 text-gray-500 mb-1">
                      <Timer className="w-4 h-4" />
                      <span className="text-xs">Interval</span>
                    </div>
                    <p className="text-white font-medium">{journey.weight}s</p>
                  </div>
                  <div className="bg-gray-800/50 rounded-xl p-3">
                    <div className="flex items-center gap-2 text-gray-500 mb-1">
                      <Clock className="w-4 h-4" />
                      <span className="text-xs">Timeout</span>
                    </div>
                    <p className="text-white font-medium">{journey.timeout}s</p>
                  </div>
                </div>

                <div className="flex items-center justify-between pt-4 border-t border-gray-700/50">
                  <div className="flex items-center gap-2">
                    {journey.last_status === 'passed' ? (
                      <CheckCircle2 className="w-4 h-4 text-emerald-400" />
                    ) : journey.last_status === 'failed' ? (
                      <XCircle className="w-4 h-4 text-rose-400" />
                    ) : (
                      <Activity className="w-4 h-4 text-amber-400" />
                    )}
                    <span className={`text-sm font-medium ${getStatusTextColor(journey.last_status)}`}>
                      {journey.last_status === 'unknown' ? 'Not run yet' : journey.last_status.charAt(0).toUpperCase() + journey.last_status.slice(1)}
                    </span>
                    {journey.last_run && (
                      <span className="text-gray-500 text-sm">
                        • {formatTime(journey.last_run)}
                      </span>
                    )}
                  </div>
                  <div className="flex items-center gap-1.5">
                    <div className={`w-2 h-2 rounded-full ${getStatusColor(journey.last_status)}`} />
                  </div>
                </div>

                {journey.avg_duration > 0 && (
                  <div className="mt-3 flex items-center gap-2 text-sm text-gray-500">
                    <Clock className="w-3.5 h-3.5" />
                    Avg: <span className="text-gray-300 font-medium">{journey.avg_duration < 1000 ? `${Math.round(journey.avg_duration)}ms` : `${(journey.avg_duration / 1000).toFixed(1)}s`}</span>
                  </div>
                )}
              </div>

              <div className="px-5 py-3 bg-gray-800/30 flex flex-wrap items-center justify-between gap-2">
                {journey.last_status === 'unknown' ? <span /> : <div className="flex items-center gap-2" title="Success rate of the last 100 runs">
                  <div className="w-16 h-1.5 bg-gray-700 rounded-full overflow-hidden">
                    <div
                      className={`h-full rounded-full ${journey.success_rate >= 90 ? 'bg-emerald-500' : journey.success_rate >= 70 ? 'bg-amber-500' : 'bg-rose-500'}`}
                      style={{ width: `${journey.success_rate}%` }}
                    />
                  </div>
                  <span className={`text-xs font-medium ${journey.success_rate >= 90 ? 'text-emerald-400' : journey.success_rate >= 70 ? 'text-amber-400' : 'text-rose-400'}`}>
                    {journey.success_rate.toFixed(1)}%
                  </span>
                </div>}
                <div className="flex items-center gap-1 ml-auto">
                  <button
                    onClick={() => handleRun(journey.id)}
                    hidden={!can('souls:write')}
                    disabled={runningId === journey.id || !journey.enabled}
                    className="p-2 text-gray-400 hover:text-white hover:bg-gray-700 rounded-lg transition-colors disabled:opacity-50"
                    title="Run Now"
                    aria-label={`Run journey ${journey.name}`}
                  >
                    {runningId === journey.id ? <Loader2 className="w-4 h-4 animate-spin" /> : <Play className="w-4 h-4" />}
                  </button>
                  <button
                    onClick={() => handleToggleEnabled(journey)}
                    hidden={!can('souls:write')}
                    className="p-2 text-gray-400 hover:text-white hover:bg-gray-700 rounded-lg transition-colors"
                    title={journey.enabled ? 'Disable' : 'Enable'}
                    aria-label={journey.enabled ? `Disable journey ${journey.name}` : `Enable journey ${journey.name}`}
                  >
                    {journey.enabled ? <Pause className="w-4 h-4" /> : <Play className="w-4 h-4" />}
                  </button>
                  <button
                    onClick={() => handleOpenEditModal(journey)}
                    hidden={!can('souls:write')}
                    className="p-2 text-gray-400 hover:text-white hover:bg-gray-700 rounded-lg transition-colors" title="Edit" aria-label={`Edit journey ${journey.name}`}>
                    <Edit className="w-4 h-4" />
                  </button>
                  <button
                    onClick={() => setSelectedJourneyForRuns(journey)}
                    className="p-2 text-gray-400 hover:text-white hover:bg-gray-700 rounded-lg transition-colors"
                    title="View History"
                    aria-label={`View run history for ${journey.name}`}
                  >
                    <Clock className="w-4 h-4" />
                  </button>
                  <button
                    onClick={() => handleDelete(journey.id)}
                    hidden={!can('souls:write')}
                    className="p-2 text-gray-400 hover:text-rose-400 hover:bg-rose-500/10 rounded-lg transition-colors"
                    title="Delete"
                    aria-label={`Delete journey ${journey.name}`}
                  >
                    <Trash2 className="w-4 h-4" />
                  </button>
                </div>
              </div>
            </div>
          ))}

          {/* Create New Card */}
          <button
            onClick={handleOpenCreateModal}
            hidden={!can('souls:write')}
            className="bg-gradient-to-br from-gray-900 to-gray-800/50 border border-dashed border-gray-700/50 rounded-2xl p-6 flex flex-col items-center justify-center gap-4 hover:border-amber-500 transition-all text-gray-500 min-h-[280px]"
          >
            <div className="w-16 h-16 rounded-full bg-gray-800 flex items-center justify-center">
              <Plus className="w-8 h-8" />
            </div>
            <div className="text-center">
              <p className="font-medium text-white">Create New Journey</p>
              <p className="text-sm text-gray-500 mt-1">Set up multi-step monitoring</p>
            </div>
          </button>
        </div>
      ) : !error && filteredJourneys.length === 0 && journeys.length === 0 ? (
        /* Empty State */
        <div className="text-center py-16">
          <Route className="w-16 h-16 text-gray-600 mx-auto mb-4" />
          <h3 className="text-xl font-semibold text-white mb-2">No journeys yet</h3>
          <p className="text-gray-400 mb-6 max-w-md mx-auto font-cormorant italic">
            A journey checks several steps in a row, such as signing in and placing an order
          </p>
          <button
            onClick={handleOpenCreateModal}
            hidden={!can('souls:write')}
            className="px-6 py-3 bg-amber-600 hover:bg-amber-500 text-white rounded-xl transition-colors"
          >
            Create First Journey
          </button>
        </div>
      ) : !error && filteredJourneys.length === 0 ? (
        /* Filtered Empty State */
        <div className="text-center py-16">
          <Route className="w-16 h-16 text-gray-600 mx-auto mb-4" />
          <h3 className="text-xl font-semibold text-white mb-2">No journeys match your filters</h3>
          <p className="text-gray-400 mb-6 max-w-md mx-auto">
            Try adjusting your search or filters
          </p>
          <button
            onClick={() => { setSearch(''); setFilter('all') }}
            className="px-6 py-3 bg-amber-600 hover:bg-amber-500 text-white rounded-xl transition-colors"
          >
            Clear Filters
          </button>
        </div>
      ) : null}
      </>
      )}

      {/* Create/Edit Modal */}
      {showCreateModal && (
        <div
          className="fixed inset-0 bg-black/50 backdrop-blur-sm flex items-center justify-center z-50"
          role="dialog"
          aria-modal="true"
          aria-labelledby="journey-modal-title"
          onKeyDown={(e) => { if (e.key === 'Escape') { setShowCreateModal(false); resetForm() } }}
        >
          <div className="bg-gray-900 border border-gray-700/50 rounded-2xl w-full max-w-2xl max-h-[90vh] flex flex-col">
            <div className="flex items-center justify-between p-6 border-b border-gray-700/50">
              <div>
                <h2 id="journey-modal-title" className="text-xl font-semibold text-white">{editingJourney ? 'Edit Journey' : 'Create Journey'}</h2>
                <p className="text-sm text-gray-400 mt-1">Multi-step synthetic monitoring workflow</p>
              </div>
              <button onClick={() => { setShowCreateModal(false); resetForm() }} className="p-2 text-gray-400 hover:text-white rounded-lg hover:bg-gray-800 transition-colors" aria-label="Close dialog">
                <X className="w-5 h-5" />
              </button>
            </div>

            <div className="flex-1 overflow-y-auto p-6 space-y-6">
              {/* Basic Info */}
              <div className="space-y-4">
                <div>
                  <label htmlFor="journey-name" className="block text-sm font-medium text-gray-300 mb-2">Name</label>
                  <input
                    id="journey-name"
                    autoFocus
                    type="text"
                    value={formName}
                    onChange={(e) => setFormName(e.target.value)}
                    placeholder="e.g., User Login Flow"
                    className="w-full bg-gray-950 border border-gray-700/50 rounded-xl px-4 py-3 text-white placeholder:text-gray-500 focus:outline-none focus:border-amber-500/50"
                  />
                </div>
                <div>
                  <label htmlFor="journey-description" className="block text-sm font-medium text-gray-300 mb-2">Description</label>
                  <textarea
                    id="journey-description"
                    value={formDescription}
                    onChange={(e) => setFormDescription(e.target.value)}
                    placeholder="Describe what this journey monitors..."
                    rows={2}
                    className="w-full bg-gray-950 border border-gray-700/50 rounded-xl px-4 py-3 text-white placeholder:text-gray-500 focus:outline-none focus:border-amber-500/50"
                  />
                </div>
                <div className="grid grid-cols-3 gap-4">
                  <div>
                    <label htmlFor="journey-interval" className="block text-sm font-medium text-gray-300 mb-2">Interval (s)</label>
                    <input
                      id="journey-interval"
                      type="number"
                      value={Number.isNaN(formInterval) ? '' : formInterval}
                      onChange={(e) => setFormInterval(parseInt(e.target.value))}
                      min={10}
                      max={3600}
                      className="w-full bg-gray-950 border border-gray-700/50 rounded-xl px-4 py-3 text-white focus:outline-none focus:border-amber-500/50"
                    />
                  </div>
                  <div>
                    <label htmlFor="journey-timeout" className="block text-sm font-medium text-gray-300 mb-2">Timeout (s)</label>
                    <input
                      id="journey-timeout"
                      type="number"
                      value={Number.isNaN(formTimeout) ? '' : formTimeout}
                      onChange={(e) => setFormTimeout(parseInt(e.target.value))}
                      min={5}
                      max={300}
                      className="w-full bg-gray-950 border border-gray-700/50 rounded-xl px-4 py-3 text-white focus:outline-none focus:border-amber-500/50"
                    />
                  </div>
                  <div className="flex items-end pb-3">
                    <label className="flex items-center gap-3 cursor-pointer">
                      <input
                        type="checkbox"
                        checked={formContinueOnFailure}
                        onChange={(e) => setFormContinueOnFailure(e.target.checked)}
                        className="w-5 h-5 rounded border-gray-600 bg-gray-800 text-amber-500 focus:ring-amber-500"
                      />
                      <span className="text-sm text-gray-300">Continue on failure</span>
                    </label>
                  </div>
                </div>
              </div>

              {/* Steps */}
              <div>
                <div className="flex items-center justify-between mb-3">
                  <h3 className="text-sm font-semibold text-white">Steps ({formSteps.length})</h3>
                  <button
                    onClick={addStep}
                    className="flex items-center gap-1.5 px-3 py-1.5 bg-amber-600/20 text-amber-400 text-sm rounded-lg hover:bg-amber-600/30 transition-colors"
                  >
                    <Plus className="w-3.5 h-3.5" />
                    Add Step
                  </button>
                </div>

                {formSteps.length === 0 && (
                  <p className="text-sm text-gray-500 text-center py-6 border border-dashed border-gray-700/50 rounded-xl">
                    No steps yet. Click "Add Step" to start building your journey.
                  </p>
                )}

                <div className="space-y-4">
                  {formSteps.map((step, stepIndex) => (
                    <div key={stepIndex} className="bg-gray-950 border border-gray-700/50 rounded-xl p-4">
                      <div className="flex items-center justify-between mb-3">
                        <span className="text-xs font-mono text-amber-400">Step {stepIndex + 1}</span>
                        <button onClick={() => removeStep(stepIndex)} className="p-1 text-gray-500 hover:text-rose-400 transition-colors" aria-label={`Remove step ${stepIndex + 1}`}>
                          <Trash2 className="w-4 h-4" />
                        </button>
                      </div>

                      <div className="grid grid-cols-3 gap-3 mb-3">
                        <input
                          type="text"
                          value={step.name}
                          onChange={(e) => updateStep(stepIndex, 'name', e.target.value)}
                          placeholder="Step name"
                          aria-label={`Step ${stepIndex + 1} name`}
                          className="bg-gray-900 border border-gray-700/50 rounded-lg px-3 py-2 text-sm text-white placeholder:text-gray-500 focus:outline-none focus:border-amber-500/50"
                        />
                        <select
                          value={step.type}
                          onChange={(e) => updateStep(stepIndex, 'type', e.target.value)}
                          aria-label={`Step ${stepIndex + 1} type`}
                          className="bg-gray-900 border border-gray-700/50 rounded-lg px-3 py-2 text-sm text-white focus:outline-none focus:border-amber-500/50"
                        >
                          {CHECK_TYPES.map(t => <option key={t} value={t}>{t.toUpperCase()}</option>)}
                        </select>
                        <input
                          type="number"
                          value={Number.isNaN(step.timeout) ? '' : step.timeout}
                          onChange={(e) => updateStep(stepIndex, 'timeout', parseInt(e.target.value))}
                          placeholder="Timeout (s)"
                          aria-label={`Step ${stepIndex + 1} timeout in seconds`}
                          title="Timeout in seconds"
                          className="bg-gray-900 border border-gray-700/50 rounded-lg px-3 py-2 text-sm text-white placeholder:text-gray-500 focus:outline-none focus:border-amber-500/50"
                        />
                      </div>
                      <div className="flex gap-3 mb-3">
                        {step.type === 'http' && (
                          <select
                            value={step.method}
                            onChange={(e) => updateStep(stepIndex, 'method', e.target.value)}
                            aria-label={`Step ${stepIndex + 1} method`}
                            className="bg-gray-900 border border-gray-700/50 rounded-lg px-3 py-2 text-sm text-white focus:outline-none focus:border-amber-500/50"
                          >
                            {(HTTP_METHODS.includes(step.method) ? HTTP_METHODS : [...HTTP_METHODS, step.method]).map(m => <option key={m} value={m}>{m}</option>)}
                          </select>
                        )}
                        <input
                          type="text"
                          value={step.target}
                          onChange={(e) => updateStep(stepIndex, 'target', e.target.value)}
                          placeholder="Target URL or host:port"
                          aria-label={`Step ${stepIndex + 1} target`}
                          className="flex-1 min-w-0 bg-gray-900 border border-gray-700/50 rounded-lg px-3 py-2 text-sm text-white placeholder:text-gray-500 focus:outline-none focus:border-amber-500/50"
                        />
                      </div>

                      {step.type === 'http' && (
                        <div className="space-y-2 mb-3">
                          <label className="flex items-center gap-2 text-xs text-gray-400">
                            <input type="checkbox" checked={step.followRedirects} onChange={(e) => updateStep(stepIndex, 'followRedirects', e.target.checked)} aria-label={`Step ${stepIndex + 1} follow redirects`} />
                            Follow redirects{!step.followRedirects && ' (off: a redirect is the answer this step checks)'}
                          </label>
                          <div className="flex items-center justify-between">
                            <span className="text-xs text-gray-500">Request headers</span>
                            <button onClick={() => updateStep(stepIndex, 'headers', [...step.headers, { name: '', value: '' }])} className="text-xs text-amber-400 hover:text-amber-300">+ Header</button>
                          </div>
                          {step.headers.map((h, hi) => (
                            <div key={hi} className="flex items-center gap-2">
                              <input type="text" value={h.name} onChange={(e) => updateHeader(stepIndex, hi, { name: e.target.value })} placeholder="Authorization" aria-label={`Step ${stepIndex + 1} header ${hi + 1} name`} className={`w-1/3 ${smallField}`} />
                              <input type="text" value={h.value} onChange={(e) => updateHeader(stepIndex, hi, { value: e.target.value })} placeholder={'Bearer ${token}'} aria-label={`Step ${stepIndex + 1} header ${hi + 1} value`} className={`flex-1 min-w-24 ${smallField}`} />
                              <button onClick={() => updateStep(stepIndex, 'headers', step.headers.filter((_, i) => i !== hi))} className="p-1 text-gray-500 hover:text-rose-400" aria-label={`Remove header ${hi + 1}`}>
                                <X className="w-3 h-3" />
                              </button>
                            </div>
                          ))}
                          {(step.body !== '' || !['GET', 'HEAD', 'OPTIONS'].includes(step.method)) && (
                            <>
                            <span className="block text-xs text-gray-500">Request body</span>
                            <textarea value={step.body} onChange={(e) => updateStep(stepIndex, 'body', e.target.value)} rows={3} placeholder={'Request body, such as {"user": "test", "password": "…"}'} aria-label={`Step ${stepIndex + 1} request body`} className={`w-full font-mono ${smallField}`} />
                            </>
                          )}
                          {[step.body, ...step.headers.map(h => h.value)].includes('[REDACTED]') && (
                            <p className="text-xs text-gray-500">[REDACTED] stands for a stored value and keeps it. Adding a step or changing an address asks you to type these values again.</p>
                          )}
                          <div className="flex items-center justify-between">
                            <span className="text-xs text-gray-500">Save from the response for later steps</span>
                            <button onClick={() => updateStep(stepIndex, 'extract', [...step.extract, { name: '', from: 'body', path: '', regex: '' }])} className="text-xs text-amber-400 hover:text-amber-300">+ Value</button>
                          </div>
                          {step.extract.map((x, xi) => (
                            <div key={xi}>
                              <div className="flex flex-wrap items-center gap-2">
                                <input type="text" value={x.name} onChange={(e) => updateExtract(stepIndex, xi, { name: e.target.value })} placeholder="token" aria-label={`Step ${stepIndex + 1} value ${xi + 1} name`} className={`w-1/4 ${smallField}`} />
                                <select value={x.from} onChange={(e) => updateExtract(stepIndex, xi, { from: e.target.value })} aria-label={`Step ${stepIndex + 1} value ${xi + 1} source`} className={smallField}>
                                  <option value="body">from JSON body</option>
                                  <option value="header">from header</option>
                                  <option value="cookie">from cookie</option>
                                </select>
                                <input type="text" value={x.path} onChange={(e) => updateExtract(stepIndex, xi, { path: e.target.value })} placeholder={x.from === 'body' ? 'data.token' : x.from === 'header' ? 'X-Request-Id' : 'session'} aria-label={`Step ${stepIndex + 1} value ${xi + 1} location`} className={`flex-1 min-w-24 ${smallField}`} />
                                <button onClick={() => updateStep(stepIndex, 'extract', step.extract.filter((_, i) => i !== xi))} className="p-1 text-gray-500 hover:text-rose-400" aria-label={`Remove value ${xi + 1}`}>
                                  <X className="w-3 h-3" />
                                </button>
                              </div>
                              {x.name.trim() && <p className="mt-1 text-xs text-gray-500">Use it in a later step as <code className="text-amber-400">{'${' + x.name.trim() + '}'}</code></p>}
                            </div>
                          ))}
                        </div>
                      )}

                      {/* Assertions */}
                      <div className="space-y-2">
                        <div className="flex items-center justify-between">
                          <span className="text-xs text-gray-500">The step passes when</span>
                          <button onClick={() => addAssertion(stepIndex)} className="text-xs text-amber-400 hover:text-amber-300">+ Add</button>
                        </div>
                        {step.assertions.map((a, ai) => (
                          <div key={ai} className="flex flex-wrap items-center gap-2">
                            <select
                              value={a.type}
                              onChange={(e) => updateAssertion(stepIndex, ai, { type: e.target.value, target: '', ...(ASSERTION_STARTS[e.target.value] ?? { operator: 'equals', expected: '' }) })}
                              aria-label={`Step ${stepIndex + 1} assertion ${ai + 1} type`}
                              className={smallField}
                            >
                              {(a.type in ASSERTION_TYPES ? Object.keys(ASSERTION_TYPES) : [...Object.keys(ASSERTION_TYPES), a.type]).map(t => <option key={t} value={t}>{ASSERTION_TYPES[t] ?? t}</option>)}
                            </select>
                            {(a.type === 'json_path' || a.type === 'header') && (
                              <input
                                type="text"
                                value={a.target}
                                onChange={(e) => updateAssertion(stepIndex, ai, { target: e.target.value })}
                                placeholder={a.type === 'header' ? 'content-type' : 'data.items[0].id'}
                                aria-label={`Step ${stepIndex + 1} assertion ${ai + 1} ${a.type === 'header' ? 'header name' : 'JSON path'}`}
                                className={`flex-1 min-w-24 ${smallField}`}
                              />
                            )}
                            <select
                              value={a.operator}
                              onChange={(e) => updateAssertion(stepIndex, ai, { operator: e.target.value })}
                              aria-label={`Step ${stepIndex + 1} assertion ${ai + 1} comparison`}
                              className={smallField}
                            >
                              {assertionOperators(a.type, a.operator).map(o => <option key={o} value={o}>{COMPARISONS[o as keyof typeof COMPARISONS] ?? o}</option>)}
                            </select>
                            <input
                              type="text"
                              value={a.expected}
                              onChange={(e) => updateAssertion(stepIndex, ai, { expected: e.target.value })}
                              placeholder="Expected"
                              aria-label={`Step ${stepIndex + 1} assertion ${ai + 1} expected value`}
                              className={`flex-1 min-w-24 ${smallField}`}
                            />
                            <button onClick={() => removeAssertion(stepIndex, ai)} className="p-1 text-gray-500 hover:text-rose-400" aria-label={`Remove assertion ${ai + 1}`}>
                              <X className="w-3 h-3" />
                            </button>
                          </div>
                        ))}
                      </div>
                    </div>
                  ))}
                </div>
              </div>
            </div>

            <div className="flex items-center justify-end gap-3 p-6 border-t border-gray-700/50">
              {formError && <p role="alert" className="mr-auto text-sm text-rose-400">{formError}</p>}
              <button
                onClick={() => { setShowCreateModal(false); resetForm() }}
                className="px-5 py-2.5 text-gray-400 hover:text-white transition-colors"
              >
                Cancel
              </button>
              <button
                onClick={() => { void handleSaveJourney() }}
                disabled={saving || !formName.trim() || formSteps.length === 0}
                className="px-5 py-2.5 bg-amber-600 hover:bg-amber-500 disabled:opacity-50 disabled:cursor-not-allowed text-white rounded-xl transition-colors font-medium"
              >
                {saving ? (
                  <span className="flex items-center gap-2"><Loader2 className="w-4 h-4 animate-spin" /> Saving...</span>
                ) : (
                  editingJourney ? 'Save Journey' : 'Create Journey'
                )}
              </button>
            </div>
          </div>
        </div>
      )}
      {selectedJourneyForRuns && (
        <JourneyRunModal
          journeyId={selectedJourneyForRuns.id}
          journeyName={selectedJourneyForRuns.name}
          onClose={() => setSelectedJourneyForRuns(null)}
        />
      )}
    </div>
  
      <ConfirmDialog
        open={deletingJourney !== null}
        title="Delete Journey"
        message={<>Are you sure you want to delete <strong className="text-[var(--text-primary)]">{journeys.find((j) => j.id === deletingJourney)?.name || 'this journey'}</strong>? This action cannot be undone.</>}
        confirmLabel="Delete"
        onConfirm={handleConfirmDelete}
        onCancel={() => setDeletingJourney(null)}
        resourceName={journeys.find((j) => j.id === deletingJourney)?.name}
      />
    </>
  )
}
