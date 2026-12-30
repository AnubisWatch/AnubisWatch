import { Bell, Search, Moon, Sun, Menu } from 'lucide-react'
import { useState, useEffect } from 'react'
import { useNavigate } from 'react-router-dom'
import { useAuth, useIncidents } from '../api/hooks'
import { useThemeStore, applyTheme, getEffectiveTheme } from '../stores/themeStore'
import { ConnectionStatus } from './ConnectionStatus'
import { WorkspaceSwitcher } from './WorkspaceSwitcher'

// Ancient Egypt decorative icons
const EyeOfHorus = () => (
  <svg className="w-5 h-5 text-[#40E0D0]" viewBox="0 0 24 24" fill="currentColor">
    <path d="M12 4.5C7 4.5 2.7 7.6 1 12C2.7 16.4 7 19.5 12 19.5C17 19.5 21.3 16.4 23 12C21.3 7.6 17 4.5 12 4.5ZM12 17C8.1 17 4.8 14.9 3.2 12C4.8 9.1 8.1 7 12 7C15.9 7 19.2 9.1 20.8 12C19.2 14.9 15.9 17 12 17ZM12 9.5C10.1 9.5 8.5 11.1 8.5 13C8.5 13.6 8.6 14.2 8.9 14.7L7.5 16.1L9.5 16.5L10.2 18.3L12 17.5C12.3 17.5 12.7 17.5 13 17.5L14.8 18.3L15.5 16.5L17.5 16.1L16.1 14.7C16.4 14.2 16.5 13.6 16.5 13C16.5 11.1 14.9 9.5 13 9.5H12Z"/>
  </svg>
)

interface HeaderProps {
  /** Opens the mobile navigation drawer; the trigger is hidden at md: and above. */
  onMenuClick?: () => void
}

export function Header({ onMenuClick }: HeaderProps = {}) {
  const [scrolled, setScrolled] = useState(false)
  const [query, setQuery] = useState('')
  const { incidents, loading, error } = useIncidents('/incidents?status=active')
  const openIncidents = (incidents ?? []).filter((incident) => incident.status !== 'resolved').length
  const { theme, setTheme } = useThemeStore()
  const { user } = useAuth()
  const navigate = useNavigate()
  const [effectiveTheme, setEffectiveTheme] = useState(() => getEffectiveTheme(theme))
  const isDark = effectiveTheme === 'dark'

  useEffect(() => {
    const handleScroll = () => setScrolled(window.scrollY > 10)
    handleScroll()
    window.addEventListener('scroll', handleScroll)
    return () => window.removeEventListener('scroll', handleScroll)
  }, [])

  useEffect(() => {
    const syncEffectiveTheme = () => setEffectiveTheme(getEffectiveTheme(theme))
    syncEffectiveTheme()

    if (theme !== 'system' || typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
      return
    }

    const media = window.matchMedia('(prefers-color-scheme: dark)')
    media.addEventListener?.('change', syncEffectiveTheme)
    return () => media.removeEventListener?.('change', syncEffectiveTheme)
  }, [theme])

  return (
    <header className={`h-16 flex items-center justify-between gap-2 px-3 sm:px-6 sticky top-0 z-50 transition-all duration-300 sacred-geometry ${
      scrolled ? 'bg-gray-950/90 backdrop-blur-xl border-b border-[#D4AF37]/20 shadow-lg shadow-black/20' : 'bg-transparent'
    }`}>
      {/* Search with Egyptian styling */}
      <div className="flex min-w-0 items-center gap-2 sm:gap-4 flex-1 max-w-md">
        {/* Mobile nav toggle */}
        <button
          onClick={onMenuClick}
          className="md:hidden p-2.5 text-gray-400 hover:text-[#D4AF37] hover:bg-[#D4AF37]/10 rounded-xl transition-all border border-transparent hover:border-[#D4AF37]/20"
          aria-label="Open navigation menu"
        >
          <Menu className="w-5 h-5" />
        </button>
        <div className="relative min-w-0 flex-1 group">
          <Search className="absolute left-4 top-1/2 -translate-y-1/2 w-4 h-4 text-gray-500 group-focus-within:text-[#D4AF37] transition-colors" />
          <input
            type="search"
            aria-label="Search monitors"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && query.trim()) {
                navigate(`/souls?q=${encodeURIComponent(query.trim())}`)
              }
            }}
            placeholder="Search monitors..."
            className="w-full bg-gray-900/50 border border-gray-800 rounded-xl pl-11 pr-4 py-2.5 text-sm text-white placeholder:text-gray-600
                       focus:outline-none focus:border-[#D4AF37]/50 focus:ring-1 focus:ring-[#D4AF37]/20
                       hover:border-gray-700 transition-all duration-300"
          />
          {/* Decorative corner */}
          <div className="absolute top-0 right-0 w-2 h-2 border-t border-r border-[#D4AF37]/30 rounded-tr-lg opacity-0 group-hover:opacity-100 transition-opacity" />
        </div>
      </div>

      {/* Right */}
      <div className="flex items-center gap-1 sm:gap-3">
        <ConnectionStatus />
        <WorkspaceSwitcher user={user} />

        {/* Theme Toggle */}
        <button
          onClick={() => {
            const newTheme = isDark ? 'light' : 'dark'
            setTheme(newTheme)
            applyTheme(newTheme)
          }}
          className="relative p-2.5 text-gray-400 hover:text-[#D4AF37] hover:bg-[#D4AF37]/10 rounded-xl transition-all group border border-transparent hover:border-[#D4AF37]/20"
          aria-label={isDark ? 'Switch to light mode' : 'Switch to dark mode'}
        >
          {isDark ? <Sun className="w-5 h-5" /> : <Moon className="w-5 h-5" />}
          <div className="absolute inset-0 rounded-xl bg-[#D4AF37]/10 scale-0 group-hover:scale-100 transition-transform" />
        </button>

        {/* Notifications */}
        <button
          onClick={() => navigate('/incidents')}
          className="relative p-2.5 text-gray-400 hover:text-[#F4D03F] hover:bg-[#D4AF37]/10 rounded-xl transition-all group border border-transparent hover:border-[#D4AF37]/20"
          aria-label={openIncidents > 0 ? `${openIncidents} open incident${openIncidents === 1 ? '' : 's'}` : loading || error ? 'Incidents' : 'No open incidents'}
        >
          <Bell className="w-5 h-5 group-hover:animate-swing" />
          {openIncidents > 0 && (
            <>
              <span className="absolute top-1.5 right-1.5 w-2 h-2 bg-[#D4AF37] rounded-full animate-pulse shadow-lg shadow-[#D4AF37]/50" />
              <span className="absolute top-1.5 right-1.5 w-2 h-2 bg-[#D4AF37] rounded-full animate-ping opacity-75" />
            </>
          )}
        </button>

        {/* User Profile - Egyptian themed */}
        <div className="flex items-center gap-3 sm:pl-4 sm:border-l border-[#D4AF37]/20">
          <div className="text-right hidden sm:block">
            <p className="text-sm font-cinzel font-semibold text-white tracking-wide">{user?.name || 'Account'}</p>
            <p className="text-xs text-gray-500">{user?.email}</p>
          </div>
          <div className="relative group hidden sm:block">
            <div className="w-10 h-10 rounded-full bg-gradient-to-br from-[#D4AF37] to-[#B8860B] flex items-center justify-center
                            shadow-lg shadow-[#D4AF37]/30 group-hover:shadow-[#D4AF37]/50 transition-all border-2 border-[#D4AF37]/50">
              <EyeOfHorus />
            </div>
          </div>
        </div>
      </div>
    </header>
  )
}
