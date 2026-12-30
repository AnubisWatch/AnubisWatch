import { useSyncExternalStore } from 'react'

export function formatDistanceToNow(date: string | Date): string {
  const now = new Date()
  const then = new Date(date)
  if (!Number.isFinite(then.getTime())) return 'Unknown time'
  const seconds = Math.floor((now.getTime() - then.getTime()) / 1000)

  if (seconds < 60) {
    return 'just now'
  }

  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) {
    return `${minutes}m ago`
  }

  const hours = Math.floor(minutes / 60)
  if (hours < 24) {
    return `${hours}h ago`
  }

  const days = Math.floor(hours / 24)
  if (days < 30) {
    return `${days}d ago`
  }

  const months = Math.floor(days / 30)
  if (months < 12) {
    return `${months}mo ago`
  }

  const years = Math.floor(months / 12)
  return `${years}y ago`
}

// ---------------------------------------------------------------------------
// Display time zone (Settings → Timezone). Empty means the viewer's own
// local time, which is also what an unknown zone falls back to.


let displayTimeZone = ''
const timeZoneListeners = new Set<() => void>()

export function isValidTimeZone(zone: string): boolean {
  if (!zone) return false
  try {
    new Intl.DateTimeFormat(undefined, { timeZone: zone })
    return true
  } catch {
    return false
  }
}

export function getDisplayTimeZone(): string {
  return displayTimeZone
}

export function setDisplayTimeZone(zone: string | null | undefined) {
  const next = zone && isValidTimeZone(zone) ? zone : ''
  if (next === displayTimeZone) return
  displayTimeZone = next
  timeZoneListeners.forEach((listener) => listener())
}

function subscribeTimeZone(listener: () => void) {
  timeZoneListeners.add(listener)
  return () => timeZoneListeners.delete(listener)
}

/** Re-renders the caller when the display time zone changes. */
export function useDisplayTimeZone(): string {
  return useSyncExternalStore(subscribeTimeZone, getDisplayTimeZone, getDisplayTimeZone)
}

function zoneOptions(options?: Intl.DateTimeFormatOptions): Intl.DateTimeFormatOptions {
  return displayTimeZone ? { ...options, timeZone: displayTimeZone } : { ...options }
}

/** Date and time in the display time zone. */
export function formatDateTime(value: string | number | Date): string {
  return new Date(value).toLocaleString(undefined, zoneOptions())
}

/** Date only, in the display time zone. */
export function formatDate(value: string | number | Date): string {
  return new Date(value).toLocaleDateString(undefined, zoneOptions())
}

/** Time only, in the display time zone. */
export function formatTime(value: string | number | Date): string {
  return new Date(value).toLocaleTimeString(undefined, zoneOptions())
}

export interface ZonedParts {
  year: number
  /** 1 to 12 */
  month: number
  day: number
  hour: number
  minute: number
  /** 0 is Sunday */
  weekday: number
}

/** Calendar fields of a moment in the display time zone. */
export function zonedParts(value: string | number | Date): ZonedParts {
  const parts: Record<string, string> = {}
  for (const { type, value: text } of new Intl.DateTimeFormat('en-US', zoneOptions({
    calendar: 'gregory', numberingSystem: 'latn', hourCycle: 'h23',
    year: 'numeric', month: 'numeric', day: 'numeric', hour: 'numeric', minute: 'numeric',
  })).formatToParts(new Date(value))) parts[type] = text
  const [year, month, day] = [Number(parts.year), Number(parts.month), Number(parts.day)]
  return {
    year, month, day,
    hour: Number(parts.hour), minute: Number(parts.minute),
    weekday: new Date(Date.UTC(year, month - 1, day)).getUTCDay(),
  }
}

/** Value for <input type="datetime-local"> in the display time zone. */
export function toDateTimeInput(value: string | number | Date): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  const p = zonedParts(date)
  const pad = (n: number, size = 2) => String(n).padStart(size, '0')
  return `${pad(p.year, 4)}-${pad(p.month)}-${pad(p.day)}T${pad(p.hour)}:${pad(p.minute)}`
}

/** Minutes east of UTC of the display time zone at a moment, now by default. */
export function displayUtcOffset(at: number = Date.now()): number {
  if (!displayTimeZone) return -new Date(at).getTimezoneOffset()
  return Math.round(Date.parse(`${toDateTimeInput(at)}Z`) / 60_000) - Math.floor(at / 60_000)
}

/** The moment that a datetime-local value names in the display time zone. */
export function fromDateTimeInput(value: string): Date {
  if (!displayTimeZone) return new Date(value)
  const wall = Date.parse(`${value}Z`)
  if (Number.isNaN(wall)) return new Date(NaN)
  // The offset at the wall time read as UTC is off by one hour at most, near a
  // clock change; the one at the result settles it.
  const first = wall - displayUtcOffset(wall) * 60_000
  return new Date(wall - displayUtcOffset(first) * 60_000)
}

const fallbackTimeZones = [
  'UTC', 'Europe/London', 'Europe/Berlin', 'Europe/Istanbul', 'Europe/Moscow',
  'Asia/Dubai', 'Asia/Kolkata', 'Asia/Shanghai', 'Asia/Tokyo', 'Australia/Sydney',
  'America/Sao_Paulo', 'America/New_York', 'America/Chicago', 'America/Denver',
  'America/Los_Angeles',
]

/** Every IANA zone the browser knows, UTC first. */
export function listTimeZones(): string[] {
  const supported = (Intl as unknown as { supportedValuesOf?: (key: string) => string[] }).supportedValuesOf
  const zones = typeof supported === 'function' ? supported('timeZone') : fallbackTimeZones
  return ['UTC', ...zones.filter((zone) => zone !== 'UTC')]
}

/**
 * Compact interval for a number of seconds, dropping zero parts: 30s, 1m,
 * 1m 30s, 5m, 1h, 1h 30m, 1d; under a second as milliseconds (500ms).
 * Non-finite or negative input renders as "—".
 */
export function formatInterval(seconds: number | null | undefined): string {
  if (seconds === null || seconds === undefined || !Number.isFinite(seconds) || seconds < 0) return '—'
  if (seconds > 0 && seconds < 1) return `${Math.round(seconds * 1000)}ms`
  let rest = Math.round(seconds)
  if (rest === 0) return '0s'
  const parts: string[] = []
  for (const [unit, size] of [['d', 86400], ['h', 3600], ['m', 60], ['s', 1]] as const) {
    const n = Math.floor(rest / size)
    rest -= n * size
    if (n > 0) parts.push(`${n}${unit}`)
  }
  return parts.join(' ')
}
