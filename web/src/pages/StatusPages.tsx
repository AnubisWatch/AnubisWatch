import { useState, useRef, useEffect } from 'react'
import {
  Globe,
  Plus,
  Edit,
  Trash2,
  Copy,
  CheckCircle2,
  XCircle,
  AlertCircle,
  Users,
  Layout,
  Link2,
  Search,
  ChevronDown,
  RefreshCw,
  Eye,
  Share2,
  Palette,
  X,
  Check,
  AlertTriangle,
  Wrench,
} from 'lucide-react'
import { ConfirmDialog } from '../components/ConfirmDialog'
import { StatusPageIncidents } from '../components/StatusPageIncidents'
import { useStatusPages, useSouls } from '../api/hooks'
import type { StatusPage, StatusPageVisibility } from '../api/client'
import { useCan } from '../utils/permissions'
import { useSafeTimeout } from '../hooks/useSafeTimeout'
import { PageHeader } from '../components/PageHeader'

const SERVICE_STATUS_LABELS: Record<string, string> = { operational: 'Operational', degraded: 'Degraded', down: 'Down', maintenance: 'Under maintenance' }

interface ServiceStatus {
  id: string
  name: string
  status: 'operational' | 'degraded' | 'down' | 'maintenance' | 'unknown'
}

const VISIBILITY_LABELS: Record<string, string> = { private: 'Private', protected: 'Password' }

// The address part suggested for a page name. Accents are dropped rather than
// the letters under them: "Ödeme Sayfası" becomes "odeme-sayfasi".
function slugFromName(name: string): string {
  return name.replace(/ı/g, 'i').normalize('NFD').replace(/[\u0300-\u036f]/g, '')
    .toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '')
}

function displayTheme(theme: StatusPage['theme']): string {
  if (!theme) return 'Dark'
  if (typeof theme === 'string') {
    return theme.charAt(0).toUpperCase() + theme.slice(1)
  }
  const background = theme.background_color
  return background === '#ffffff' || background === '#f8fafc' ? 'Light' : 'Custom'
}

function formThemeFromPage(theme: StatusPage['theme']): 'dark' | 'light' | 'custom' {
  if (theme === 'light' || theme === 'custom') return theme
  return 'dark'
}

// Shared helper for status page base URL (custom domain or default)
function getStatusPageBase(page: StatusPage): string {
  if (page.domain) return `https://${page.domain}`
  if (page.custom_domain) return `https://${page.custom_domain}`
  return ''
}

function statusPageUrl(page: StatusPage): string {
  const base = getStatusPageBase(page)
  if (base) return base
  return `${window.location.origin}/status/${page.slug}`
}

function statusPageHref(page: StatusPage): string {
  const base = getStatusPageBase(page)
  if (base) return base
  return `/status/${page.slug}`
}

export function StatusPages() {
  const later = useSafeTimeout()
  const can = useCan()
  const [search, setSearch] = useState('')
  const [filter, setFilter] = useState('all')
  const [showCreateModal, setShowCreateModal] = useState(false)
  const [refreshing, setRefreshing] = useState(false)
  const [copiedId, setCopiedId] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const saveGeneration = useRef(0)
  useEffect(() => () => { saveGeneration.current += 1 }, [])
  const [editingPage, setEditingPage] = useState<StatusPage | null>(null)
  // The page whose incidents and maintenance panel is open.
  const [incidentsPageId, setIncidentsPageId] = useState<string | null>(null)

  // Create form state
  const [formName, setFormName] = useState('')
  const [formSlug, setFormSlug] = useState('')
  // Until the address is edited by hand it follows the name.
  const [slugEdited, setSlugEdited] = useState(false)
  const [formEnabled, setFormEnabled] = useState(true)
  const [formDescription, setFormDescription] = useState('')
  const [formTheme, setFormTheme] = useState('dark')
  const [formSelectedSouls, setFormSelectedSouls] = useState<string[]>([])
  const [formVisibility, setFormVisibility] = useState<StatusPageVisibility>('public')
  const [formPassword, setFormPassword] = useState('')
  const [clearPassword, setClearPassword] = useState(false)
  const [formError, setFormError] = useState('')

  const {
    pages,
    loading,
    error,
    refetch,
    createPage,
    updatePage,
    deletePage
  } = useStatusPages()

  const { souls, loading: soulsLoading, error: soulsError } = useSouls()

  const resetForm = () => {
    saveGeneration.current += 1
    setFormName('')
    setFormSlug('')
    setSlugEdited(false)
    setFormEnabled(true)
    setFormDescription('')
    setFormTheme('dark')
    setFormSelectedSouls([])
    setFormVisibility('public')
    setFormPassword('')
    setClearPassword(false)
    setFormError('')
    setEditingPage(null)
    setSaving(false)
  }

  const handleOpenCreateModal = () => {
    resetForm()
    setShowCreateModal(true)
  }

  const handleOpenEditPage = (page: StatusPage) => {
    saveGeneration.current += 1
    setEditingPage(page)
    setFormName(page.name)
    setFormSlug(page.slug)
    setSlugEdited(true)
    setFormEnabled(page.enabled)
    setFormDescription(page.description || '')
    setFormTheme(formThemeFromPage(page.theme))
    setFormSelectedSouls(page.souls || [])
    setFormVisibility(page.visibility || 'public')
    setFormPassword('')
    setClearPassword(false)
    setFormError('')
    setSaving(false)
    setShowCreateModal(true)
  }

  const handleSavePage = async () => {
    if (!formName.trim() || !formSlug.trim()) return
    // The API refuses a password-protected page without a password; say so
    // before sending.
    if (formVisibility === 'protected' && !clearPassword && formPassword.trim() === '' && !editingPage?.password_set) {
      setFormError('A password-protected page needs a password.')
      return
    }
    setFormError('')
    const generation = saveGeneration.current
    setSaving(true)
    try {
      // PUT replaces the whole page: start from the stored page so groups,
      // incidents, logo, favicon, custom colours and uptime_days survive.
      // Incidents and announcements are left out: they have their own
      // endpoints, and echoing a stale copy would drop updates posted since
      // the page was loaded. The server keeps fields a PUT omits.
      const { id: _id, password_set: _passwordSet, incidents: _incidents, announcements: _announcements, subscriber_count: _subscriberCount, ...stored } = editingPage ?? ({} as Partial<StatusPage>)
      void _id
      void _subscriberCount
      void _passwordSet
      void _incidents
      void _announcements
      const payload: Omit<StatusPage, 'id' | 'subscriber_count'> = {
        ...stored,
        name: formName,
        slug: formSlug,
        description: formDescription,
        theme: formTheme,
        visibility: formVisibility,
        enabled: formEnabled,
        domain: editingPage?.domain,
        custom_domain: editingPage?.custom_domain,
        souls: formSelectedSouls,
        uptime_days: editingPage?.uptime_days || 90
      } as Omit<StatusPage, 'id' | 'subscriber_count'>
      // The API reads a present-but-empty "password" as "clear it", so only send
      // the field when the operator changed or cleared it. Sending it on every
      // edit would silently wipe the stored password.
      if (clearPassword) {
        payload.password = ''
      } else if (formPassword.trim() !== '') {
        payload.password = formPassword
      }
      if (editingPage) {
        await updatePage(editingPage.id, payload)
      } else {
        await createPage(payload)
      }
      if (generation !== saveGeneration.current) return
      setShowCreateModal(false)
      resetForm()
    } catch (err) {
      if (generation === saveGeneration.current) {
        setFormError(err instanceof Error ? err.message : 'Failed to save the status page')
      }
    } finally {
      if (generation === saveGeneration.current) setSaving(false)
    }
  }

  const toggleSoul = (soulId: string) => {
    setFormSelectedSouls(prev =>
      prev.includes(soulId) ? prev.filter(id => id !== soulId) : [...prev, soulId]
    )
  }

  const handleRefresh = async () => {
    setRefreshing(true)
    await refetch()
    later(() => setRefreshing(false), 500)
  }

  const [actionError, setActionError] = useState<string | null>(null)

  const handleCopyUrl = async (url: string, id: string) => {
    setActionError(null)
    try {
      await navigator.clipboard.writeText(url)
    } catch {
      // Browsers offer no clipboard over plain http.
      setActionError(`The browser does not allow copying here. The address is ${url}`)
      return
    }
    setCopiedId(id)
    later(() => setCopiedId(null), 2000)
  }

  const handleShareUrl = async (page: StatusPage) => {
    const url = statusPageUrl(page)
    if ('share' in navigator && typeof navigator.share === 'function') {
      try {
        await navigator.share({ title: page.name, url })
        return
      } catch (err) {
        if (err instanceof DOMException && err.name === 'AbortError') return
      }
    }
    await handleCopyUrl(url, page.id)
  }

  const [deletingPage, setDeletingPage] = useState<string | null>(null)

  const handleDelete = async (id: string) => {
   setDeletingPage(id)
  }

  const handleConfirmDelete = async () => {
   if (!deletingPage) return
   const id = deletingPage
   setDeletingPage(null)
   setActionError(null)
   try {
     await deletePage(id)
   } catch (err) {
     setActionError(`Could not delete the status page: ${err instanceof Error ? err.message : 'Unknown error'}`)
   }
  }

  const filteredPages = pages.filter(page => {
    const matchesSearch = page.name.toLowerCase().includes(search.toLowerCase()) ||
                         page.description?.toLowerCase().includes(search.toLowerCase())
    const matchesFilter = filter === 'all' ||
                         (filter === 'enabled' && page.enabled) ||
                         (filter === 'disabled' && !page.enabled)
    return matchesSearch && matchesFilter
  })

  const stats = {
    total: pages.length,
    active: pages.filter(p => p.enabled).length,
    // Confirmed email subscribers, counted by the server per page.
    subscribers: pages.reduce((acc, p) => acc + (p.subscriber_count ?? 0), 0),
    domains: pages.filter(p => p.domain || p.custom_domain).length
  }

  // Map souls to service status
  const soulStatus: ServiceStatus[] = souls.map(soul => ({
    id: soul.id,
    name: soul.name,
    status: !soul.enabled ? 'unknown'
      : soul.status === 'healthy' ? 'operational'
      : soul.status === 'unhealthy' ? 'down'
      : soul.status === 'degraded' || soul.status === 'maintenance' ? soul.status : 'unknown'
  }))

  const getStatusIcon = (status: string) => {
    switch (status) {
      case 'operational': return <CheckCircle2 className="w-5 h-5 text-emerald-400" />
      case 'degraded': return <AlertCircle className="w-5 h-5 text-amber-400" />
      case 'down': return <XCircle className="w-5 h-5 text-rose-400" />
      case 'maintenance': return <Wrench className="w-5 h-5 text-blue-400" />
      default: return <AlertCircle className="w-5 h-5 text-gray-400" />
    }
  }

  return (<>
    <div className="space-y-8">
      {/* Header */}
      <PageHeader title="Status Pages" lore="Temple Squares" description="Pages that show your visitors whether your services are up.">
          <button
            onClick={handleRefresh}
            className={`p-2.5 bg-gray-800 hover:bg-gray-700 text-gray-300 rounded-xl transition-all ${refreshing ? 'animate-spin' : ''}`}
            aria-label="Refresh status pages"
          >
            <RefreshCw className="w-5 h-5" />
          </button>
          <button
            onClick={handleOpenCreateModal}
            hidden={!can('settings:write')}
            className="flex items-center gap-2 px-4 py-2.5 bg-amber-600 hover:bg-amber-500 text-white rounded-xl transition-all font-medium shadow-lg shadow-amber-600/20"
          >
            <Plus className="w-4 h-4" />
            Create Page
          </button>
      </PageHeader>

      {loading ? (
        <div className="flex items-center justify-center py-32" role="status" aria-label="Loading status pages">
          <div className="w-10 h-10 border-2 border-amber-500/30 border-t-amber-500 rounded-full animate-spin" />
        </div>
      ) : error ? (
        <div className="text-center py-16">
          <AlertCircle className="w-12 h-12 text-rose-500 mx-auto mb-4" />
          <p className="text-gray-400">{error}</p>
          <button
            onClick={handleRefresh}
            className="mt-4 px-4 py-2 bg-amber-600 hover:bg-amber-500 text-white rounded-lg transition-colors"
          >
            Try Again
          </button>
        </div>
      ) : (
        <>
      {/* Stats */}
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-4">
        <div className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl p-5">
          <div className="flex items-start justify-between">
            <div>
              <p className="text-gray-400 text-sm font-medium">Total Pages</p>
              <p className="text-3xl font-bold text-white mt-1">{stats.total}</p>
            </div>
            <div className="w-10 h-10 bg-gray-800 rounded-xl flex items-center justify-center">
              <Layout className="w-5 h-5 text-amber-400" />
            </div>
          </div>
        </div>

        <div className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl p-5">
          <div className="flex items-start justify-between">
            <div>
              <p className="text-gray-400 text-sm font-medium">Active</p>
              <p className="text-3xl font-bold text-emerald-400 mt-1">{stats.active}</p>
            </div>
            <div className="w-10 h-10 bg-emerald-500/10 rounded-xl flex items-center justify-center">
              <CheckCircle2 className="w-5 h-5 text-emerald-400" />
            </div>
          </div>
        </div>

        <div className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl p-5">
          <div className="flex items-start justify-between">
            <div>
              <p className="text-gray-400 text-sm font-medium">Subscribers</p>
              <p className="text-3xl font-bold text-blue-400 mt-1">{stats.subscribers}</p>
            </div>
            <div className="w-10 h-10 bg-blue-500/10 rounded-xl flex items-center justify-center">
              <Users className="w-5 h-5 text-blue-400" />
            </div>
          </div>
        </div>

        <div className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl p-5">
          <div className="flex items-start justify-between">
            <div>
              <p className="text-gray-400 text-sm font-medium">Custom Domains</p>
              <p className="text-3xl font-bold text-purple-400 mt-1">{stats.domains}</p>
            </div>
            <div className="w-10 h-10 bg-purple-500/10 rounded-xl flex items-center justify-center">
              <Link2 className="w-5 h-5 text-purple-400" />
            </div>
          </div>
        </div>
      </div>

      {actionError && (
        <p role="alert" className="bg-rose-500/10 border border-rose-500/20 rounded-2xl p-4 text-sm text-rose-400 break-words">{actionError}</p>
      )}

      {/* Filters */}
      <div className="flex flex-col sm:flex-row items-stretch sm:items-center gap-4">
        <div className="relative flex-1 max-w-md">
          <Search className="absolute left-4 top-1/2 -translate-y-1/2 w-4 h-4 text-gray-500" />
          <input
            type="text"
            placeholder="Search status pages..."
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            className="w-full bg-gray-900 border border-gray-700/50 rounded-xl pl-11 pr-4 py-3 text-sm text-white placeholder:text-gray-500 focus:outline-none focus:border-amber-500/50 transition-colors"
          />
        </div>

        <div className="relative">
          <Search className="absolute left-3 top-1/2 -translate-y-1/2 w-4 h-4 text-gray-500" />
          <select
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
            className="bg-gray-900 border border-gray-700/50 rounded-xl pl-10 pr-8 py-3 text-sm text-white focus:outline-none focus:border-amber-500/50 appearance-none cursor-pointer"
          >
            <option value="all">All Pages</option>
            <option value="enabled">Active Only</option>
            <option value="disabled">Disabled Only</option>
          </select>
          <ChevronDown className="absolute right-3 top-1/2 -translate-y-1/2 w-4 h-4 text-gray-500 pointer-events-none" />
        </div>
      </div>

      {/* Status Pages Grid */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-5">
        {filteredPages.map((page) => (
          <div
            key={page.id}
            className="bg-gradient-to-br from-gray-900 to-gray-800/50 border border-gray-700/50 rounded-2xl overflow-hidden hover:border-gray-600 transition-all group"
          >
            <div className="p-5">
              <div className="flex items-start justify-between mb-4">
                <div className="flex items-center gap-4">
                  <div className={`w-14 h-14 rounded-xl flex items-center justify-center ${
                    page.enabled ? 'bg-amber-500/10' : 'bg-gray-800'
                  }`}>
                    <Globe className={`w-7 h-7 ${page.enabled ? 'text-amber-400' : 'text-gray-500'}`} />
                  </div>
                  <div>
                    <h3 className="font-semibold text-white text-lg">{page.name}</h3>
                    <p className="text-sm text-gray-500 mt-0.5">
                      {statusPageUrl(page)}
                    </p>
                    {page.description && (
                      <p className="text-sm text-gray-400 mt-1">{page.description}</p>
                    )}
                  </div>
                </div>
                <div className="flex items-center gap-2 shrink-0">
                {page.visibility && VISIBILITY_LABELS[page.visibility] && (
                  <span className="px-2.5 py-1 rounded-lg text-xs font-semibold bg-gray-800 text-gray-300">{VISIBILITY_LABELS[page.visibility]}</span>
                )}
                <span className={`px-2.5 py-1 rounded-lg text-xs font-semibold ${
                  page.enabled ? 'bg-emerald-500/10 text-emerald-400' : 'bg-gray-800 text-gray-500'
                }`}>
                  {page.enabled ? 'Active' : 'Disabled'}
                </span>
                </div>
              </div>

              {/* Services Preview */}
              <div className="mb-4">
                <p className="text-sm text-gray-400 mb-3 flex items-center gap-2">
                  <Layout className="w-4 h-4" />
                  Services Status
                </p>
                <div className="space-y-2">
                  {(page.souls || []).slice(0, 3).map((soulId: string) => {
                    const soul = soulStatus.find(s => s.id === soulId)
                    return soul ? (
                      <div key={soulId} className="flex items-center justify-between py-2.5 px-3 bg-gray-800/50 rounded-xl">
                        <div className="flex items-center gap-3">
                          {getStatusIcon(soul.status)}
                          <span className="text-sm text-gray-300">{soul.name}</span>
                        </div>
                        <span className="text-xs text-gray-400">{SERVICE_STATUS_LABELS[soul.status] ?? 'No data yet'}</span>
                      </div>
                    ) : null
                  })}
                  {(page.souls || []).length > 3 && (
                    <p className="text-sm text-gray-500 text-center py-2">
                      +{(page.souls || []).length - 3} more services
                    </p>
                  )}
                  {(page.souls || []).length === 0 && (
                    <p className="text-sm text-gray-500 text-center py-2">
                      No services linked
                    </p>
                  )}
                </div>
              </div>

              {/* Stats Row */}
              <div className="grid grid-cols-3 gap-4 pt-4 border-t border-gray-700/50">
                <div>
                  <p className="text-xs text-gray-500 mb-1">Subscribers</p>
                  <p className="text-lg font-semibold text-blue-400">{page.subscriber_count ?? 0}</p>
                </div>
                <div>
                  <p className="text-xs text-gray-500 mb-1">Theme</p>
                  <div className="flex items-center gap-2">
                    <Palette className="w-4 h-4 text-purple-400" />
                    <p className="text-lg font-semibold text-purple-400">{displayTheme(page.theme)}</p>
                  </div>
                </div>
                <div>
                  <p className="text-xs text-gray-500 mb-1">Services</p>
                  <p className="text-lg font-semibold text-white">{(page.souls || []).length}</p>
                </div>
              </div>
            </div>

            {/* Actions */}
            <div className="px-5 py-3 bg-gray-800/30 flex items-center justify-between">
              <div className="flex items-center gap-2">
                <button
                  onClick={() => { void handleCopyUrl(statusPageUrl(page), page.id) }}
                  className="flex items-center gap-2 px-3 py-1.5 text-sm text-gray-400 hover:text-white hover:bg-gray-700 rounded-lg transition-colors"
                >
                  {copiedId === page.id ? <Check className="w-4 h-4 text-emerald-400" /> : <Copy className="w-4 h-4" />}
                  {copiedId === page.id ? 'Copied!' : 'Copy URL'}
                </button>
                <a
                  href={statusPageHref(page)}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="flex items-center gap-2 px-3 py-1.5 text-sm text-gray-400 hover:text-white hover:bg-gray-700 rounded-lg transition-colors"
                >
                  <Eye className="w-4 h-4" />
                  View
                </a>
              </div>
              <div className="flex items-center gap-1">
                <button hidden={!can('settings:write')} onClick={() => handleOpenEditPage(page)} className="p-2 text-gray-400 hover:text-white hover:bg-gray-700 rounded-lg transition-colors" aria-label={`Edit status page ${page.name}`} title="Edit">
                  <Edit className="w-4 h-4" />
                </button>
                <button onClick={() => setIncidentsPageId(page.id)} className="p-2 text-gray-400 hover:text-amber-300 hover:bg-gray-700 rounded-lg transition-colors" aria-label={`Incidents for status page ${page.name}`} title="Incidents & maintenance">
                  <AlertTriangle className="w-4 h-4" />
                </button>
                <button onClick={() => { void handleShareUrl(page) }} className="p-2 text-gray-400 hover:text-white hover:bg-gray-700 rounded-lg transition-colors" aria-label={`Share status page ${page.name}`} title="Share">
                  <Share2 className="w-4 h-4" />
                </button>
                <button
                  onClick={() => handleDelete(page.id)}
                  hidden={!can('settings:write')}
                  className="p-2 text-gray-400 hover:text-rose-400 hover:bg-rose-500/10 rounded-lg transition-colors"
                  aria-label={`Delete status page ${page.name}`}
                  title="Delete"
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
          hidden={!can('settings:write')}
          className="bg-gradient-to-br from-gray-900 to-gray-800/50 border border-dashed border-gray-700/50 rounded-2xl p-6 flex flex-col items-center justify-center gap-4 hover:border-amber-500 transition-all text-gray-500 min-h-[400px]"
        >
          <div className="w-16 h-16 rounded-full bg-gray-800 flex items-center justify-center">
            <Plus className="w-8 h-8" />
          </div>
          <div className="text-center">
            <p className="font-medium text-white">Create Status Page</p>
            <p className="text-sm text-gray-500 mt-1">Set up a public status page</p>
          </div>
        </button>
      </div>

      {/* Empty State */}
      {pages.length === 0 && !loading && (
        <div className="text-center py-16">
          <Globe className="w-16 h-16 text-gray-600 mx-auto mb-4" />
          <h3 className="text-xl font-semibold text-white mb-2">No status pages yet</h3>
          <p className="text-gray-400 mb-6">Create your first public status page to communicate service status to your users</p>
          <button
            onClick={handleOpenCreateModal}
            hidden={!can('settings:write')}
            className="px-6 py-3 bg-amber-600 hover:bg-amber-500 text-white rounded-xl transition-colors"
          >
            Create Your First Page
          </button>
        </div>
      )}
        </>
      )}

      {/* Create/Edit Modal */}
      {showCreateModal && (
        <div
          className="fixed inset-0 bg-black/50 backdrop-blur-sm flex items-center justify-center z-50"
          role="dialog"
          aria-modal="true"
          aria-labelledby="statuspage-modal-title"
          onKeyDown={(e) => { if (e.key === 'Escape') { setShowCreateModal(false); resetForm() } }}
        >
          <div className="bg-gray-900 border border-gray-700/50 rounded-2xl w-full max-w-xl max-h-[90vh] flex flex-col">
            <div className="flex items-center justify-between p-6 border-b border-gray-700/50">
              <div>
                <h2 id="statuspage-modal-title" className="text-xl font-semibold text-white">{editingPage ? 'Edit Status Page' : 'Create Status Page'}</h2>
                <p className="text-sm text-gray-400 mt-1">Public status page for your services</p>
              </div>
              <button onClick={() => { setShowCreateModal(false); resetForm() }} className="p-2 text-gray-400 hover:text-white rounded-lg hover:bg-gray-800 transition-colors" aria-label="Close dialog">
                <X className="w-5 h-5" />
              </button>
            </div>

            <div className="flex-1 overflow-y-auto p-6 space-y-5">
              <div>
                <label htmlFor="status-page-name" className="block text-sm font-medium text-gray-300 mb-2">Name</label>
                <input
                  id="status-page-name"
                  autoFocus
                  type="text"
                  value={formName}
                  onChange={(e) => { setFormName(e.target.value); if (!slugEdited) setFormSlug(slugFromName(e.target.value)) }}
                  placeholder="e.g., API Status"
                  className="w-full bg-gray-950 border border-gray-700/50 rounded-xl px-4 py-3 text-white placeholder:text-gray-500 focus:outline-none focus:border-amber-500/50"
                />
              </div>

              <div>
                <label htmlFor="status-page-slug" className="block text-sm font-medium text-gray-300 mb-2">Address</label>
                <div className="flex items-center gap-2">
                  <span className="text-sm text-gray-500 font-mono">/status/</span>
                  <input
                    id="status-page-slug"
                    type="text"
                    value={formSlug}
                    onChange={(e) => { const slug = e.target.value.toLowerCase().replace(/[^a-z0-9-]/g, ''); setFormSlug(slug); setSlugEdited(slug !== '') }}
                    placeholder="api-status"
                    className="flex-1 bg-gray-950 border border-gray-700/50 rounded-xl px-4 py-3 text-white font-mono placeholder:text-gray-500 focus:outline-none focus:border-amber-500/50"
                  />
                </div>
              </div>

              <div>
                <label htmlFor="status-page-description" className="block text-sm font-medium text-gray-300 mb-2">Description</label>
                <textarea
                  id="status-page-description"
                  value={formDescription}
                  onChange={(e) => setFormDescription(e.target.value)}
                  placeholder="Real-time status of all our services..."
                  rows={2}
                  className="w-full bg-gray-950 border border-gray-700/50 rounded-xl px-4 py-3 text-white placeholder:text-gray-500 focus:outline-none focus:border-amber-500/50"
                />
              </div>

              <div>
                <label htmlFor="status-page-visibility" className="block text-sm font-medium text-gray-300 mb-2">Visibility</label>
                <select
                  id="status-page-visibility"
                  value={formVisibility}
                  onChange={(e) => setFormVisibility(e.target.value as StatusPageVisibility)}
                  className="w-full bg-gray-950 border border-gray-700/50 rounded-xl px-4 py-3 text-white focus:outline-none focus:border-amber-500/50"
                >
                  <option value="public">Public — anyone with the link</option>
                  <option value="private">Private — signed-in users of this workspace</option>
                  <option value="protected">Password protected</option>
                </select>
              </div>

              {(formVisibility === 'protected' || editingPage?.password_set) && (
                <div>
                  <label htmlFor="status-page-password" className="block text-sm font-medium text-gray-300 mb-2">Page password</label>
                  <input
                    id="status-page-password"
                    type="password"
                    value={formPassword}
                    onChange={(e) => { setFormPassword(e.target.value); setClearPassword(false) }}
                    placeholder={editingPage?.password_set ? 'Leave blank to keep the current password' : 'Required for a protected page'}
                    className="w-full bg-gray-950 border border-gray-700/50 rounded-xl px-4 py-3 text-white placeholder:text-gray-500 focus:outline-none focus:border-amber-500/50"
                  />
                  <div className="flex items-center justify-between mt-2">
                    <p className="text-xs text-gray-500">
                      {editingPage?.password_set && !clearPassword ? 'A password is set.' : 'No password set.'}
                    </p>
                    {editingPage?.password_set && !clearPassword && (
                      <button
                        type="button"
                        onClick={() => { setClearPassword(true); setFormPassword('') }}
                        className="text-xs text-amber-400 hover:text-amber-300"
                      >
                        Remove password
                      </button>
                    )}
                  </div>
                </div>
              )}

              <label className="flex items-center gap-3 cursor-pointer">
                <input
                  type="checkbox"
                  checked={formEnabled}
                  onChange={(e) => setFormEnabled(e.target.checked)}
                  className="w-5 h-5 rounded border-gray-600 bg-gray-800 text-emerald-500 focus:ring-emerald-500"
                />
                <span className="text-sm text-gray-300">Enabled: visitors can open the page</span>
              </label>

              <div>
                <label className="block text-sm font-medium text-gray-300 mb-3">Theme</label>
                <div className="grid grid-cols-3 gap-3">
                  {(editingPage?.theme === 'custom' ? ['dark', 'light', 'custom'] as const : ['dark', 'light'] as const).map((theme) => (
                    <button
                      key={theme}
                      onClick={() => setFormTheme(theme)}
                      className={`p-3 rounded-xl text-center text-sm font-medium transition-all ${
                        formTheme === theme
                          ? 'bg-amber-500/10 border-2 border-amber-500 text-amber-400'
                          : 'bg-gray-950 border border-gray-700/50 text-gray-400 hover:border-gray-600'
                      }`}
                    >
                      {theme.charAt(0).toUpperCase() + theme.slice(1)}
                    </button>
                  ))}
                </div>
              </div>

              <div>
                <label className="block text-sm font-medium text-gray-300 mb-2">Linked Services</label>
                {souls.length === 0 ? (
                  <p className="text-sm text-gray-500 py-4 text-center border border-dashed border-gray-700/50 rounded-xl">
                    {soulsLoading ? 'Loading monitors…' : soulsError ? `Monitors could not be loaded: ${soulsError}` : 'No monitors yet. Add one first.'}
                  </p>
                ) : (
                  <div className="space-y-2 max-h-48 overflow-y-auto">
                    {souls.map((soul) => {
                      const selected = formSelectedSouls.includes(soul.id)
                      return (
                        <button
                          key={soul.id}
                          onClick={() => toggleSoul(soul.id)}
                          aria-pressed={selected}
                          className={`w-full flex items-center gap-3 px-4 py-2.5 rounded-xl transition-all text-left ${
                            selected
                              ? 'bg-amber-500/10 border border-amber-500/30'
                              : 'bg-gray-950 border border-gray-700/50 hover:border-gray-600'
                          }`}
                        >
                          <div className={`w-4 h-4 rounded border flex items-center justify-center ${
                            selected ? 'bg-amber-500 border-amber-500' : 'border-gray-600'
                          }`}>
                            {selected && <Check className="w-3 h-3 text-white" />}
                          </div>
                          <span className="text-sm text-white">{soul.name}</span>
                          <span className="text-xs text-gray-500 ml-auto">{soul.type}</span>
                        </button>
                      )
                    })}
                  </div>
                )}
              </div>
            </div>

            {formError && (
              <p role="alert" className="px-6 py-3 text-sm text-red-400 border-t border-gray-700/50">{formError}</p>
            )}

            <div className="flex items-center justify-end gap-3 p-6 border-t border-gray-700/50">
              <button
                onClick={() => { setShowCreateModal(false); resetForm() }}
                className="px-5 py-2.5 text-gray-400 hover:text-white transition-colors"
              >
                Cancel
              </button>
              <button
                onClick={() => { void handleSavePage() }}
                disabled={saving || !formName.trim() || !formSlug.trim()}
                className="px-5 py-2.5 bg-amber-600 hover:bg-amber-500 disabled:opacity-50 disabled:cursor-not-allowed text-white rounded-xl transition-colors font-medium"
              >
                {saving ? 'Saving...' : editingPage ? 'Save Status Page' : 'Create Status Page'}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  
      {incidentsPageId && pages.find((p) => p.id === incidentsPageId) && (
        <StatusPageIncidents
          page={pages.find((p) => p.id === incidentsPageId) as StatusPage}
          souls={souls.map((soul) => ({ id: soul.id, name: soul.name }))}
          onClose={() => setIncidentsPageId(null)}
        />
      )}
      <ConfirmDialog
        open={deletingPage !== null}
        title="Delete Status Page"
        message={<>Are you sure you want to delete <strong className="text-[var(--text-primary)]">{pages.find((p) => p.id === deletingPage)?.name || 'this status page'}</strong>? This action cannot be undone.</>}
        confirmLabel="Delete"
        onConfirm={handleConfirmDelete}
        onCancel={() => setDeletingPage(null)}
        resourceName={pages.find((p) => p.id === deletingPage)?.name}
      />
    </>
  )
}
