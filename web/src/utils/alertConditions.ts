import type { AlertRule } from '../api/client'

/** The conditions the rule form can edit. Anything else is "custom". */
export type EditableCondition = 'downtime' | 'response_time' | 'error_rate' | 'ssl_expiry'

export const editableConditions: { value: EditableCondition; label: string; help: string }[] = [
  { value: 'downtime', label: 'Monitor or journey is down', help: 'Alerts after this many failed checks, or journey runs, in a row.' },
  { value: 'response_time', label: 'Response is slow', help: 'Alerts when a check takes longer than this. Journeys are not covered: give their steps a response time check.' },
  { value: 'error_rate', label: 'Too many failed checks', help: 'Alerts when this share of the checks, or journey runs, in the period fail.' },
  { value: 'ssl_expiry', label: 'Certificate expires soon', help: 'Alerts when the TLS certificate has fewer days left than this.' },
]

/** Starting values of a condition; threshold is in ms, percent or days. */
export const conditionDefaults: Record<EditableCondition, { threshold: number; duration: number; consecutive: number }> = {
  downtime: { threshold: 0, duration: 60, consecutive: 2 },
  response_time: { threshold: 2000, duration: 60, consecutive: 1 },
  error_rate: { threshold: 20, duration: 300, consecutive: 1 },
  ssl_expiry: { threshold: 14, duration: 60, consecutive: 1 },
}

const statusWords: Record<string, string> = {
  alive: 'up',
  dead: 'down',
  degraded: 'degraded',
  embalmed: 'in maintenance',
  unknown: 'unknown',
}

const statusWord = (status: unknown) => statusWords[String(status ?? '')] ?? (String(status ?? '') || 'any')

/** Seconds as the largest whole unit: 90 → "90 sec", 300 → "5 min". */
export function formatSeconds(seconds: number): string {
  if (seconds >= 86400 && seconds % 86400 === 0) return `${seconds / 86400} d`
  if (seconds >= 3600 && seconds % 3600 === 0) return `${seconds / 3600} h`
  if (seconds >= 60 && seconds % 60 === 0) return `${seconds / 60} min`
  return `${seconds} sec`
}

function describePrimary(rule: Pick<AlertRule, 'condition' | 'threshold' | 'duration' | 'consecutive' | 'conditions'>): string {
  switch (rule.condition) {
    case 'downtime': {
      const n = rule.consecutive || 1
      return n > 1 ? `Down for ${n} checks in a row` : 'Down on the first failed check'
    }
    case 'response_time':
      return `Response slower than ${rule.threshold} ms`
    case 'error_rate':
      return `${rule.threshold}% or more of checks fail${rule.duration ? ` within ${formatSeconds(rule.duration)}` : ''}`
    case 'ssl_expiry':
      return `Certificate expires in less than ${rule.threshold} days`
  }
  const stored = rule.conditions?.[0]
  switch (stored?.type) {
    case 'status_change':
      return `Status changes from ${statusWord(stored.from)} to ${statusWord(stored.to)}`
    case 'status_for':
      return `Status stays ${statusWord(stored.status)}`
    case 'recovery':
      return 'Monitor recovers'
    case 'degraded':
      return 'Monitor is degraded'
    case 'threshold':
      return `${stored.metric || 'latency'} ${stored.operator || '>'} ${String(stored.value || (stored.threshold ?? stored.value ?? ''))}`
    default:
      return stored?.type ? `Custom condition (${stored.type.replace(/_/g, ' ')})` : 'No condition'
  }
}

/** A rule's trigger in words. Further conditions are alternatives (OR). */
export function describeRule(rule: Pick<AlertRule, 'condition' | 'threshold' | 'duration' | 'consecutive' | 'conditions'>): string {
  const more = (rule.conditions?.length ?? 0) - 1
  return describePrimary(rule) + (more > 0 ? `, or ${more} more condition${more === 1 ? '' : 's'}` : '')
}
