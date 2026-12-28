import { create } from 'zustand'
import { api } from '../api/client'
import { fetchAllPages } from '../api/pagination'
import type { Soul, Judgment } from '../api/client'

const initialCheckRequests = new Map<string, symbol>()

interface SoulStore {
  souls: Soul[]
  pagination: { total: number; has_more: boolean } | null
  loading: boolean
  error: string | null
  /** Whether the list was ever read; until then it says nothing about the monitors. */
  loaded: boolean
  /** Why the last read of the list failed. `error` also holds failed changes. */
  loadError: string | null
  initialChecks: Record<string, 'running' | 'failed'>
  fetchSouls: () => Promise<void>
  // The changes reject when the server refuses them, so the page can say so.
  createSoul: (soul: Omit<Soul, 'id' | 'created_at' | 'updated_at'>) => Promise<Soul | null>
  retryInitialCheck: (id: string) => Promise<Judgment | null>
  updateSoul: (id: string, soul: Partial<Soul>) => Promise<Soul | null>
  deleteSoul: (id: string) => Promise<void>
}

function statusFromJudgment(status: Judgment['status']): Soul['status'] {
  switch (status) {
    case 'passed':
      return 'healthy'
    case 'failed':
      return 'unhealthy'
    case 'degraded':
      return 'degraded'
    case 'maintenance':
      return 'maintenance'
    default:
      return 'unknown'
  }
}

function mergeJudgmentStatus(soul: Soul, judgment: Judgment): Soul {
  return {
    ...soul,
    status: statusFromJudgment(judgment.status),
    latency: judgment.latency,
    last_check: judgment.timestamp,
  }
}

function removeInitialCheck(
  initialChecks: Record<string, 'running' | 'failed'>,
  soulID: string
): Record<string, 'running' | 'failed'> {
  return Object.fromEntries(Object.entries(initialChecks).filter(([id]) => id !== soulID))
}

export const useSoulStore = create<SoulStore>((set, get) => ({
  souls: [],
  pagination: null,
  loading: false,
  error: null,
  loaded: false,
  loadError: null,
  initialChecks: {},

  fetchSouls: async () => {
    set({ loading: true, error: null })
    try {
      // Every page: the API defaults to 20 rows and the page lists them all.
      const result = await fetchAllPages<Soul>('/souls')
      if (result) {
        set({ souls: result.data, pagination: result.pagination ?? null, loading: false, loaded: true, loadError: null })
      } else {
        set({ loading: false, loaded: true, loadError: null })
      }
    } catch (err) {
      const message = err instanceof Error ? err.message : 'Unknown error'
      set({ error: message, loadError: message, loading: false })
    }
  },

  createSoul: async (soul) => {
    set({ loading: true, error: null })
    try {
      const result = await api.post<Soul>('/souls', soul)
      if (result) {
        set((state) => ({ souls: [...state.souls, result], loading: false }))

        // A heartbeat soul is judged by its pings; there is nothing to check.
        if (result.enabled && result.type !== 'heartbeat') {
          void get().retryInitialCheck(result.id)
        }
      } else {
        set({ loading: false })
      }
      return result ?? null
    } catch (err) {
      set({ error: err instanceof Error ? err.message : 'Unknown error', loading: false })
      throw err
    }
  },

  retryInitialCheck: async (id) => {
    const request = Symbol()
    initialCheckRequests.set(id, request)
    set((state) => ({
      initialChecks: { ...state.initialChecks, [id]: 'running' },
    }))

    try {
      const judgment = await api.post<Judgment>(`/souls/${id}/check`)
      if (initialCheckRequests.get(id) !== request) return judgment
      set((state) => ({
        souls: state.souls.map((s) => (s.id === id ? mergeJudgmentStatus(s, judgment) : s)),
        initialChecks: removeInitialCheck(state.initialChecks, id),
      }))
      return judgment
    } catch {
      if (initialCheckRequests.get(id) !== request) return null
      set((state) => ({
        initialChecks: { ...state.initialChecks, [id]: 'failed' },
      }))
      return null
    } finally {
      if (initialCheckRequests.get(id) === request) initialCheckRequests.delete(id)
    }
  },

  updateSoul: async (id, soul) => {
    set({ loading: true, error: null })
    try {
      const existing = get().souls.find((s) => s.id === id)
      const payload = existing ? { ...existing, ...soul, id } : soul
      const result = await api.put<Soul>(`/souls/${id}`, payload)
      if (result) {
        set((state) => ({
          souls: state.souls.map((s) => (s.id === id ? result : s)),
          loading: false,
        }))
      } else {
        set({ loading: false })
      }
      return result ?? null
    } catch (err) {
      set({ error: err instanceof Error ? err.message : 'Unknown error', loading: false })
      throw err
    }
  },

  deleteSoul: async (id) => {
    set({ loading: true, error: null })
    try {
      await api.delete(`/souls/${id}`)
      set((state) => ({
        souls: state.souls.filter((s) => s.id !== id),
        loading: false,
      }))
    } catch (err) {
      set({ error: err instanceof Error ? err.message : 'Unknown error', loading: false })
      throw err
    }
  },
}))
