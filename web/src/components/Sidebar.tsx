import { NavLink, useLocation } from 'react-router-dom'
import { LayoutDashboard, Radar, ListChecks, Bell, Route, Network, Globe, Settings, LogOut, LayoutGrid, AlertOctagon, Wrench, X, ScrollText } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { api, type Stats } from '../api/client'
import { useAuth } from '../api/hooks'
import { useWebSocket } from '../hooks/webSocketContext'
import { DEFAULT_BRANDING, DEFAULT_LOGO, useBrandingStore } from '../stores/brandingStore'

interface SidebarProps {
  /** Mobile drawer visibility; ignored at md: and above where the sidebar is always shown. */
  open?: boolean
  onClose?: () => void
}

const navItems = [
  { path: '/', icon: LayoutDashboard, label: 'Overview', lore: 'Hall of Judgment' },
  { path: '/souls', icon: Radar, label: 'Monitors', lore: 'Essence' },
  { path: '/judgments', icon: ListChecks, label: 'Checks', lore: 'Weighings' },
  { path: '/alerts', icon: Bell, label: 'Alerts', lore: 'Divine Warnings' },
  { path: '/incidents', icon: AlertOctagon, label: 'Incidents', lore: 'Cries of Chaos' },
  { path: '/maintenance', icon: Wrench, label: 'Maintenance', lore: 'Sacred Rest' },
  { path: '/reports', icon: ScrollText, label: 'Reports', lore: "Scrolls of Ma'at" },
  { path: '/journeys', icon: Route, label: 'Journeys', lore: 'Voyages' },
  { path: '/dashboards', icon: LayoutGrid, label: 'Dashboards', lore: 'Sacred Charts' },
  { path: '/cluster', icon: Network, label: 'Cluster', lore: 'Necropolis' },
  { path: '/status-pages', icon: Globe, label: 'Status Pages', lore: 'Temple Squares' },
  { path: '/settings', icon: Settings, label: 'Settings', lore: 'Pharaoh\'s Chamber' },
]

// Ancient Egypt themed decorative component
const AnkhDecoration = () => (
  <svg className="w-4 h-4 text-[#D4AF37] opacity-60" viewBox="0 0 24 24" fill="currentColor">
    <path d="M12 2C10 2 8.5 3.5 8.5 5.5C8.5 6.5 9 7.5 10 8.2V22H14V8.2C15 7.5 15.5 6.5 15.5 5.5C15.5 3.5 14 2 12 2ZM8 12V10H16V12H8Z"/>
  </svg>
)

type SoulCounts = Pick<Stats['souls'], 'total' | 'healthy' | 'dead' | 'degraded'>

const REALM_STATUS_REFRESH_MS = 60_000
const REALM_STATUS_CHANGE_MS = 2_000

// The overall state shown on every page. It polls slowly and follows only
// judgments that change a monitor's status: the overview is computed from 24 h of history.
function RealmStatus() {
  const [counts, setCounts] = useState<SoulCounts | null>(null)
  const { lastMessage } = useWebSocket()
  const known = useRef(new Map<string, string>())
  const refresh = useRef<ReturnType<typeof setTimeout> | null>(null)
  const load = useRef(() => {})

  useEffect(() => {
    let active = true
    load.current = () => {
      api
        .get<Stats>('/stats/overview')
        .then((stats) => { if (active) setCounts(stats?.souls ?? null) })
        .catch(() => { if (active) setCounts(null) })
    }
    load.current()
    const timer = window.setInterval(() => load.current(), REALM_STATUS_REFRESH_MS)
    return () => {
      active = false
      if (refresh.current) clearTimeout(refresh.current)
      refresh.current = null
      window.clearInterval(timer)
    }
  }, [])

  // A monitor that changes state, or is new, shows here soon and not only
  // after a minute. A pending refresh is not postponed by further changes.
  useEffect(() => {
    if (lastMessage?.type === 'judgment') {
      const judgment = (lastMessage.payload ?? lastMessage.data) as { soul_id?: string; status?: string } | undefined
      if (!judgment?.soul_id || !judgment.status || known.current.get(judgment.soul_id) === judgment.status) return
      known.current.set(judgment.soul_id, judgment.status)
    } else if (lastMessage?.type !== 'soul_update') {
      return
    }
    refresh.current ??= setTimeout(() => {
      refresh.current = null
      load.current()
    }, REALM_STATUS_CHANGE_MS)
  }, [lastMessage])

  let title = 'Waiting for checks'
  let detail = 'No results yet'
  let dot = 'bg-gray-500'
  let text = 'text-gray-400'
  if (counts) {
    if (counts.total === 0) title = 'No monitors yet'
    detail = counts.total === 0 ? 'Add one to start' : `${counts.healthy} of ${counts.total} healthy`
    if (counts.dead > 0) {
      title = counts.dead === 1 ? '1 monitor is down' : `${counts.dead} monitors are down`
      dot = 'bg-rose-500'
      text = 'text-rose-400'
    } else if (counts.degraded > 0) {
      title = counts.degraded === 1 ? '1 monitor is degraded' : `${counts.degraded} monitors are degraded`
      dot = 'bg-amber-500'
      text = 'text-amber-400'
    } else if (counts.healthy > 0) {
      title = 'All systems healthy'
      dot = 'bg-[#40E0D0]'
      text = 'text-[#40E0D0]'
    }
  }

  return (
    <div role="status" className="relative px-3 py-2.5 bg-gradient-to-r from-[#1E4D2B]/20 to-[#1E4D2B]/5 rounded-xl border border-[#40E0D0]/20 overflow-hidden">
      <div className="absolute inset-0 nile-wave opacity-30" />
      <div className="relative flex items-center gap-3">
        <div className={`w-3 h-3 rounded-full ${dot}`} />
        <div className="flex-1">
          <p className="text-sm font-semibold text-white">{title}</p>
          <p className={`text-xs ${text}`}>{detail}</p>
        </div>
      </div>
    </div>
  )
}

export function Sidebar({ open = false, onClose }: SidebarProps = {}) {
  const location = useLocation()
  const { logout } = useAuth()
  const branding = useBrandingStore((state) => state.branding)
  const customTitle = branding.title !== DEFAULT_BRANDING.title
  const currentPath = useMemo(() => location.pathname, [location])

  // Close the mobile drawer with Escape
  useEffect(() => {
    if (!open || !onClose) return
    const handleKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
    }
    document.addEventListener('keydown', handleKey)
    return () => document.removeEventListener('keydown', handleKey)
  }, [open, onClose])

  return (
    <>
      {/* Mobile backdrop */}
      {open && (
        <div
          className="fixed inset-0 z-40 bg-black/60 backdrop-blur-sm md:hidden"
          onClick={onClose}
          aria-hidden="true"
        />
      )}

      <aside
        aria-label="Main navigation"
        className={`w-72 bg-gradient-to-b from-gray-950 via-[#0a0a15] to-gray-950 border-r border-[#D4AF37]/20 flex flex-col h-screen backdrop-blur-xl hieroglyph-pattern
          fixed inset-y-0 left-0 z-50 transition-transform duration-300 ${open ? 'translate-x-0' : '-translate-x-full'}
          md:translate-x-0 md:sticky md:top-0 md:z-auto`}
      >
      {/* Mobile close button */}
      <button
        onClick={onClose}
        className="md:hidden absolute top-3 right-3 p-2 text-gray-400 hover:text-[#D4AF37] hover:bg-[#D4AF37]/10 rounded-lg transition-all"
        aria-label="Close navigation menu"
      >
        <X className="w-5 h-5" />
      </button>

      {/* Ancient Egypt decorative top border */}
      <div className="h-1 bg-gradient-to-r from-transparent via-[#D4AF37] to-transparent" />

      {/* Logo - Ancient Egypt themed */}
      <div className="px-5 py-3 border-b border-[#D4AF37]/20">
        <div className="flex items-center gap-4">
          {/* Jackal Logo */}
          <div className="relative w-11 h-11 shrink-0">
            <div className="absolute inset-0 bg-[#D4AF37]/30 rounded-full blur-lg animate-pulse" />
            <div className="relative w-11 h-11 rounded-full bg-gradient-to-br from-[#1a1a2e] to-[#0a0a15] flex items-center justify-center
                          border-2 border-[#D4AF37] shadow-lg shadow-[#D4AF37]/30 glow-gold">
              <img src={branding.logo || DEFAULT_LOGO} alt={branding.title} className="w-8 h-8 object-contain" />
            </div>
          </div>

          {customTitle ? (
            <div className="min-w-0">
              <h1 className="text-xl font-cinzel font-bold gradient-gold-shine tracking-wide break-words">{branding.title}</h1>
            </div>
          ) : (
            <div>
              <h1 className="text-2xl font-cinzel font-bold gradient-gold-shine tracking-wider">Anubis</h1>
              <div className="flex items-center gap-1">
                <AnkhDecoration />
                <p className="text-xs text-[#D4AF37] font-philosopher tracking-[0.2em] uppercase">Watch</p>
                <AnkhDecoration />
              </div>
            </div>
          )}
        </div>

      </div>

      {/* Nav - Ancient Egypt themed */}
      <nav className="flex-1 min-h-0 px-3 py-2 space-y-0.5 overflow-y-auto">
        {navItems.map((item) => {
          const IconComponent = item.icon
          const isActive = currentPath === item.path || (item.path !== '/' && currentPath.startsWith(`${item.path}/`))

          return (
            <NavLink
              key={item.path}
              to={item.path}
              onClick={onClose}
              className={`group flex items-center gap-3 px-3 py-2 rounded-lg transition-all duration-300 relative overflow-hidden
                ${isActive
                  ? 'bg-gradient-to-r from-[#D4AF37]/20 via-[#D4AF37]/10 to-transparent text-[#F4D03F] border-l-2 border-[#D4AF37]'
                  : 'text-gray-400 hover:text-[#D4AF37] hover:bg-[#D4AF37]/5 border-l-2 border-transparent'
                }`}
            >
              {/* Hover glow effect */}
              <div className={`absolute inset-0 bg-gradient-to-r from-[#D4AF37]/10 to-transparent opacity-0 group-hover:opacity-100 transition-opacity duration-300`} />

              <div className={`relative z-10 ${isActive ? 'animate-bounce-subtle' : ''}`}>
                <IconComponent className={`w-5 h-5 transition-all duration-300 ${isActive ? 'text-[#F4D03F]' : 'group-hover:text-[#D4AF37]'}`} />
                {isActive && (
                  <div className="absolute -inset-1 bg-[#D4AF37]/30 rounded-full blur-sm" />
                )}
              </div>

              <span className="relative z-10 text-sm font-medium">{item.label}</span>
              <span aria-hidden="true" className="relative z-10 ml-auto truncate text-[11px] font-cormorant italic text-[#D4AF37]/50">{item.lore}</span>

            </NavLink>
          )
        })}
      </nav>

      {/* Status - Ancient Egypt themed */}
      <div className="px-3 py-3 space-y-1">
        <RealmStatus />

        {/* Logout button */}
        <button
          onClick={logout}
          className="flex items-center gap-3 w-full px-3 py-2 text-gray-400 hover:text-[#D4AF37] hover:bg-[#D4AF37]/10 rounded-xl transition-all group border border-transparent hover:border-[#D4AF37]/20"
        >
          <LogOut className="w-5 h-5 group-hover:rotate-180 transition-transform duration-500" />
          <span className="text-sm font-medium">Log out</span>
        </button>
      </div>

      </aside>
    </>
  )
}
