import { ConfigFileBadge } from '../components/ConfigFileBadge'
import { useState, useRef, useEffect } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import {
 Bell,
 Plus,
  Check,
  AlertTriangle,
  AlertCircle,
  Info,
  Trash2,
  Edit,
  TestTube,
  Search,
  Filter,
  ChevronDown,
  RefreshCw,
  Mail,
  MessageSquare,
  Phone,
  Webhook,
  Settings,
  BellRing,
  ToggleRight,
  Loader2,
  Send,
  Smartphone,
  X
} from 'lucide-react'
import { useAuth, useChannels, useIncidents, useRules } from '../api/hooks'
import type { AlertChannel, AlertRule } from '../api/client'
import { RuleScopeFields } from '../components/RuleScopeFields'
import { buildRuleScope, everyMonitor, ruleScopeForm, ruleScopeProblem } from '../utils/ruleScope'
import { ConfirmDialog } from '../components/ConfirmDialog'
import { monitorLink } from '../utils/monitorLink'
import { useCan } from '../utils/permissions'
import { useSafeTimeout } from '../hooks/useSafeTimeout'
import { formatDate, formatDateTime, useDisplayTimeZone } from '../utils/date'
import { describeApiError } from '../utils/quota'
import { ownsServers } from '../utils/serverAlerts'
import { PageHeader } from '../components/PageHeader'
import { conditionDefaults, describeRule, editableConditions, type EditableCondition } from '../utils/alertConditions'

type Severity = 'critical' | 'warning' | 'info'
type ChannelType = 'slack' | 'email' | 'pagerduty' | 'webhook' | 'discord' | 'telegram' | 'opsgenie' | 'ntfy' | 'sms'

// Config fields for channel types whose form is generated rather than
// hand-written. Keys match the backend dispatchers (internal/alert).
interface ChannelField {
  key: string
  label: string
  placeholder?: string
  secret?: boolean
  required?: boolean
  list?: boolean
  options?: string[]
}

const REDACTED = '[REDACTED]'
const isRedacted = (value: unknown) => value === REDACTED || (Array.isArray(value) && value.includes(REDACTED))

// The settings that tell two channels apart, as far as this user may see them.
function channelSummary(config: Record<string, unknown>): string {
  const show = (key: string) => (config[key] === undefined || isRedacted(config[key]) ? '' : [config[key]].flat().join(', '))
  const to = show('to')
  const host = show('smtp_host')
  return [
    to && `To ${to}`,
    host && `via ${host}${show('smtp_port') && `:${show('smtp_port')}`}`,
    show('chat_id') && `Chat ${show('chat_id')}`,
    show('server'), show('provider'), show('region').toUpperCase(),
  ].filter(Boolean).join(' ')
}

const waiting = (count: number) => `${count} notification${count === 1 ? '' : 's'} waiting`

const generatedChannelFields: Partial<Record<ChannelType, ChannelField[]>> = {
  email: [
    { key: 'username', label: 'SMTP Username', placeholder: 'Optional' },
    { key: 'password', label: 'SMTP Password', secret: true, placeholder: 'Optional' },
    { key: 'tls', label: 'TLS', options: ['auto', 'starttls', 'implicit', 'none'] },
  ],
  telegram: [
    { key: 'bot_token', label: 'Bot Token', secret: true, required: true, placeholder: '123456:ABC-DEF…' },
    { key: 'chat_id', label: 'Chat ID', required: true, placeholder: '-1001234567890' },
  ],
  opsgenie: [
    { key: 'api_key', label: 'API Key', secret: true, required: true },
    { key: 'region', label: 'Region', options: ['us', 'eu'] },
  ],
  ntfy: [
    { key: 'server', label: 'Server', placeholder: 'https://ntfy.sh' },
    { key: 'topic', label: 'Topic', required: true, placeholder: 'anubis-alerts' },
    { key: 'token', label: 'Access Token', secret: true, placeholder: 'Optional' },
  ],
  sms: [
    { key: 'provider', label: 'Provider', required: true, options: ['twilio', 'vonage'] },
    { key: 'account_sid', label: 'Account SID (Twilio)' },
    { key: 'auth_token', label: 'Auth Token (Twilio)', secret: true },
    { key: 'api_key', label: 'API Key (Vonage)' },
    { key: 'api_secret', label: 'API Secret (Vonage)', secret: true },
    { key: 'from', label: 'From Number', required: true, placeholder: '+15551234567' },
    { key: 'to', label: 'Recipients', required: true, list: true, placeholder: '+15557654321, +15550000000' },
  ],
}

const severityConfig: Record<Severity, { icon: typeof AlertCircle; color: string; bg: string; label: string }> = {
  critical: { icon: AlertCircle, color: 'text-rose-400', bg: 'bg-rose-500/10', label: 'Critical' },
  warning: { icon: AlertTriangle, color: 'text-amber-400', bg: 'bg-amber-500/10', label: 'Warning' },
  info: { icon: Info, color: 'text-blue-400', bg: 'bg-blue-500/10', label: 'Info' },
}

const channelConfig: Record<ChannelType, { icon: typeof Mail; color: string; bg: string; label: string }> = {
  slack: { icon: MessageSquare, color: 'text-purple-400', bg: 'bg-purple-500/10', label: 'Slack' },
  email: { icon: Mail, color: 'text-blue-400', bg: 'bg-blue-500/10', label: 'Email' },
  pagerduty: { icon: Phone, color: 'text-rose-400', bg: 'bg-rose-500/10', label: 'PagerDuty' },
  webhook: { icon: Webhook, color: 'text-emerald-400', bg: 'bg-emerald-500/10', label: 'Webhook' },
  discord: { icon: MessageSquare, color: 'text-indigo-400', bg: 'bg-indigo-500/10', label: 'Discord' },
  telegram: { icon: Send, color: 'text-sky-400', bg: 'bg-sky-500/10', label: 'Telegram' },
  opsgenie: { icon: BellRing, color: 'text-orange-400', bg: 'bg-orange-500/10', label: 'OpsGenie' },
  ntfy: { icon: BellRing, color: 'text-teal-400', bg: 'bg-teal-500/10', label: 'ntfy' },
  sms: { icon: Smartphone, color: 'text-lime-400', bg: 'bg-lime-500/10', label: 'SMS' },
}

function RuleNumber({ id, label, value, max, onChange }: { id: string; label: string; value: number; max?: number; onChange: (value: number) => void }) {
  return (
    <div>
      <label htmlFor={id} className="block text-sm font-medium text-gray-300 mb-2">{label}</label>
      <input
        id={id}
        type="number"
        min={1}
        max={max}
        value={value > 0 ? value : ''}
        onChange={(e) => onChange(Math.min(parseInt(e.target.value) || 0, max ?? Infinity))}
        className="w-full bg-gray-950 border border-gray-700/50 rounded-xl px-4 py-3 text-white focus:outline-none focus:border-amber-500/50"
      />
    </div>
  )
}

export function Alerts() {
  // Dates follow Settings → Timezone; re-render when it changes.
  useDisplayTimeZone()
  const later = useSafeTimeout()
  const can = useCan()
  const { user } = useAuth()
  // The getting-started steps open the forms with ?new=channel or ?new=rule.
  const [searchParams] = useSearchParams()
  const requestedForm = searchParams.get('new')
  const [activeTab, setActiveTab] = useState<'rules' | 'channels' | 'history'>(requestedForm === 'channel' ? 'channels' : 'rules')
  const [search, setSearch] = useState('')
  const [severityFilter, setSeverityFilter] = useState('all')
  const [showChannelModal, setShowChannelModal] = useState(requestedForm === 'channel')
  const [showRuleModal, setShowRuleModal] = useState(requestedForm === 'rule')
  const [editingChannel, setEditingChannel] = useState<AlertChannel | null>(null)
  const [editingRule, setEditingRule] = useState<AlertRule | null>(null)
  const [testingChannel, setTestingChannel] = useState<string | null>(null)
  const [testResult, setTestResult] = useState<{ id: string; success: boolean; message: string } | null>(null)
  const [saving, setSaving] = useState(false)
  const saveGeneration = useRef(0)
  useEffect(() => () => { saveGeneration.current += 1 }, [])
  const [channelFormError, setChannelFormError] = useState<string | null>(null)
  const [ruleFormError, setRuleFormError] = useState<string | null>(null)

  // Channel form state
  const [channelName, setChannelName] = useState('')
  const [channelType, setChannelType] = useState<ChannelType>('webhook')
  const [channelWebhookUrl, setChannelWebhookUrl] = useState('')
  const [channelEmail, setChannelEmail] = useState('')
  const [channelSlackUrl, setChannelSlackUrl] = useState('')
  const [channelDiscordUrl, setChannelDiscordUrl] = useState('')
  const [channelPagerDutyKey, setChannelPagerDutyKey] = useState('')
  const [channelSmtpHost, setChannelSmtpHost] = useState('')
  const [channelSmtpPort, setChannelSmtpPort] = useState('587')
  const [channelSmtpFrom, setChannelSmtpFrom] = useState('')
  const [channelEnabled, setChannelEnabled] = useState(true)
  const [channelServerAlerts, setChannelServerAlerts] = useState(false)
  const [channelExtra, setChannelExtra] = useState<Record<string, string>>({})

  // Rule form state
  const [ruleName, setRuleName] = useState('')
  const [ruleCondition, setRuleCondition] = useState('downtime')
  const [ruleThreshold, setRuleThreshold] = useState(conditionDefaults.downtime.threshold)
  const [ruleSeverity, setRuleSeverity] = useState<Severity>('critical')
  const [ruleConsecutive, setRuleConsecutive] = useState(conditionDefaults.downtime.consecutive)
  const [ruleDuration, setRuleDuration] = useState(conditionDefaults.downtime.duration)
  const [ruleEnabled, setRuleEnabled] = useState(true)
  const [ruleChannels, setRuleChannels] = useState<string[]>([])
  const [ruleAutoResolve, setRuleAutoResolve] = useState(true)
  const [ruleScope, setRuleScope] = useState(everyMonitor)
  const [ruleScopeChanged, setRuleScopeChanged] = useState(false)

  const resetChannelForm = () => {
    saveGeneration.current += 1
    setChannelName('')
    setChannelType('webhook')
    setChannelWebhookUrl('')
    setChannelEmail('')
    setChannelSlackUrl('')
    setChannelDiscordUrl('')
    setChannelPagerDutyKey('')
    setChannelSmtpHost('')
    setChannelSmtpPort('587')
    setChannelSmtpFrom('')
    setChannelEnabled(true)
    setChannelServerAlerts(false)
    setChannelExtra({})
    setChannelFormError(null)
    setEditingChannel(null)
    setSaving(false)
  }

  // Each condition measures something else, so its numbers start over.
  const changeRuleCondition = (condition: EditableCondition) => {
    const defaults = conditionDefaults[condition]
    setRuleCondition(condition)
    setRuleThreshold(defaults.threshold)
    setRuleDuration(defaults.duration)
    setRuleConsecutive(defaults.consecutive)
  }

  const resetRuleForm = () => {
    saveGeneration.current += 1
    setRuleName('')
    changeRuleCondition('downtime')
    setRuleSeverity('critical')
    setRuleEnabled(true)
    setRuleChannels([])
    setRuleAutoResolve(true)
    setRuleScope(everyMonitor)
    setRuleScopeChanged(false)
    setRuleFormError(null)
    setEditingRule(null)
    setSaving(false)
  }

  const handleOpenEditChannel = (channel: AlertChannel) => {
    resetChannelForm()
    setEditingChannel(channel)
    setChannelName(channel.name)
    setChannelType(channel.type as ChannelType)
    // A redacted value is not shown; leaving its field empty keeps it.
    const config = Object.fromEntries(Object.entries(channel.config || {}).filter(([, value]) => !isRedacted(value)))
    setChannelWebhookUrl(typeof config.url === 'string' ? config.url : '')
    setChannelEmail(Array.isArray(config.to) ? config.to.filter((value): value is string => typeof value === 'string').join(', ') : typeof config.to === 'string' ? config.to : typeof config.email === 'string' ? config.email : '')
    setChannelSlackUrl(typeof config.webhook_url === 'string' && channel.type === 'slack' ? config.webhook_url : '')
    setChannelDiscordUrl(typeof config.webhook_url === 'string' && channel.type === 'discord' ? config.webhook_url : '')
    setChannelPagerDutyKey(typeof config.integration_key === 'string' ? config.integration_key : '')
    setChannelSmtpHost(typeof config.smtp_host === 'string' ? config.smtp_host : '')
    setChannelSmtpPort(typeof config.smtp_port === 'number' ? String(config.smtp_port) : typeof config.smtp_port === 'string' ? config.smtp_port : '587')
    setChannelSmtpFrom(typeof config.from === 'string' ? config.from : '')
    setChannelEnabled(channel.enabled)
    setChannelServerAlerts(channel.server_alerts ?? false)
    const extra: Record<string, string> = {}
    for (const field of generatedChannelFields[channel.type as ChannelType] ?? []) {
      const value = config[field.key]
      if (Array.isArray(value)) extra[field.key] = value.filter((v): v is string => typeof v === 'string').join(', ')
      else if (typeof value === 'string' || typeof value === 'number') extra[field.key] = String(value)
    }
    setChannelExtra(extra)
    setShowChannelModal(true)
  }

  const handleOpenEditRule = (rule: AlertRule) => {
    resetRuleForm()
    setEditingRule(rule)
    setRuleName(rule.name)
    setRuleCondition(rule.condition || 'response_time')
    setRuleThreshold(rule.threshold ?? 0)
    setRuleSeverity(rule.severity as Severity)
    setRuleConsecutive(rule.consecutive || 1)
    setRuleDuration(rule.duration || 60)
    setRuleEnabled(rule.enabled)
    // A deleted channel has no checkbox, so it could not be unticked.
    setRuleChannels((rule.channels || []).filter(id => channelsLoading || channelsError || channels.some(c => c.id === id)))
    setRuleAutoResolve(rule.auto_resolve ?? false)
    setRuleScope(ruleScopeForm(rule.scope))
    setShowRuleModal(true)
  }

  const handleOpenNewRule = () => {
    resetRuleForm()
    setRuleChannels(channels.filter(channel => channel.enabled).map(channel => channel.id))
    setShowRuleModal(true)
  }

  const toggleRuleChannel = (id: string) => {
    setRuleChannels(current => current.includes(id) ? current.filter(c => c !== id) : [...current, id])
  }

  const {
    channels,
    loading: channelsLoading,
    error: channelsError,
    refetch: refetchChannels,
    createChannel,
    updateChannel,
    deleteChannel,
    testChannel
  } = useChannels()

  // Add Rule preselects the enabled channels; a form opened by link has to
  // wait until they are loaded.
  const preselect = useRef(requestedForm === 'rule')
  useEffect(() => {
    if (!preselect.current || channelsLoading) return
    preselect.current = false
    setRuleChannels(channels.filter(channel => channel.enabled).map(channel => channel.id))
  }, [channels, channelsLoading])

  const {
    rules,
    loading: rulesLoading,
    error: rulesError,
    refetch: refetchRules,
    createRule,
    updateRule,
    deleteRule
  } = useRules()

  const {
    incidents,
    loading: incidentsLoading,
    error: incidentsError,
    refetch: refetchIncidents,
    acknowledgeIncident
  } = useIncidents()

  // Channels that accept nothing right now. The page follows them until they
  // are back.
  const failingChannels = channels.filter(channel => channel.enabled && channel.delivery?.failing_since)
  const anyFailing = failingChannels.length > 0
  useEffect(() => {
    if (!anyFailing) return
    const timer = window.setInterval(() => void refetchChannels(), 30_000)
    return () => window.clearInterval(timer)
  }, [anyFailing, refetchChannels])

  const handleRefresh = async () => {
    if (activeTab === 'channels') await refetchChannels()
    if (activeTab === 'rules') await refetchRules()
    if (activeTab === 'history') await Promise.allSettled([refetchIncidents()])
  }

  const handleTestChannel = async (id: string) => {
    setTestingChannel(id)
    setTestResult(null)
    let delivered = false
    try {
      const result = await testChannel(id)
      const success = result.status === 'test sent' || result.status === 'sent' || result.status === 'success'
      delivered = success
      setTestResult({
        id,
        success,
        message: success ? 'Test notification sent successfully!' : `Test failed: ${result.status}`,
      })
    } catch (err) {
      setTestResult({ id, success: false, message: err instanceof Error ? err.message : 'Test failed' })
    } finally {
      setTestingChannel(null)
      // A reason for a failure stays until the next test.
      if (delivered) later(() => setTestResult(null), 5000)
    }
  }

  const handleToggleChannel = async (id: string, enabled: boolean) => {
    try {
      await updateChannel(id, { enabled: !enabled })
    } catch (err) {
      setTestResult({ id, success: false, message: describeApiError(err, 'Failed to change the channel') })
    }
  }

  // A change the server refused must not look as if it had worked.
  const [actionError, setActionError] = useState<string | null>(null)
  const act = async (failed: string, action: () => Promise<unknown>) => {
    setActionError(null)
    try {
      await action()
    } catch (err) {
      setActionError(`${failed}: ${err instanceof Error ? err.message : 'Unknown error'}`)
    }
  }

  const handleToggleRule = async (id: string, enabled: boolean) => {
    await act('Could not change the rule', () => updateRule(id, { enabled: !enabled }))
  }

  const [deletingChannelId, setDeletingChannelId] = useState<string | null>(null)
  const [deletingRuleId, setDeletingRuleId] = useState<string | null>(null)

  const handleDeleteChannel = async (id: string) => {
   setDeletingChannelId(id)
  }

  const handleConfirmDeleteChannel = async () => {
   if (!deletingChannelId) return
   const id = deletingChannelId
   setDeletingChannelId(null)
   await act('Could not delete the channel', () => deleteChannel(id))
  }

  const handleDeleteRule = async (id: string) => {
   setDeletingRuleId(id)
  }

  const handleConfirmDeleteRule = async () => {
   if (!deletingRuleId) return
   const id = deletingRuleId
   setDeletingRuleId(null)
   await act('Could not delete the rule', () => deleteRule(id))
  }

  const handleSaveChannel = async () => {
    if (!isChannelFormValid) {
      setChannelFormError(channelValidationMessage)
      return
    }
    setChannelFormError(null)
    const generation = saveGeneration.current
    setSaving(true)
    try {
      const config: Record<string, unknown> = {}
      if (channelType === 'webhook') config.url = channelWebhookUrl || REDACTED
      else if (channelType === 'email') {
        config.smtp_host = channelSmtpHost
        config.smtp_port = Number(channelSmtpPort) || 587
        config.from = channelSmtpFrom
        config.to = channelEmail.split(',').map(email => email.trim()).filter(Boolean)
      }
      else if (channelType === 'slack') config.webhook_url = channelSlackUrl || REDACTED
      else if (channelType === 'discord') config.webhook_url = channelDiscordUrl || REDACTED
      else if (channelType === 'pagerduty') config.integration_key = channelPagerDutyKey || REDACTED
      for (const field of generatedChannelFields[channelType] ?? []) {
        const value = (channelExtra[field.key] ?? '').trim()
        if (value === '') {
          // An emptied value the form had shown is removed. A secret is never
          // shown, so its empty field keeps what is stored.
          const stored = editingChannel?.type === channelType ? editingChannel.config?.[field.key] : undefined
          if (!field.secret && stored && !isRedacted(stored)) config[field.key] = ''
          continue
        }
        config[field.key] = field.list ? value.split(',').map(v => v.trim()).filter(Boolean) : value
      }

      // PUT replaces the whole channel: keep the stored filters, rate limit,
      // retry policy and any config keys the form does not show. A type change
      // starts from a clean config.
      const sameType = editingChannel?.type === channelType
      const payload = {
        ...(editingChannel ?? {}),
        name: channelName,
        type: channelType,
        config: sameType ? { ...editingChannel.config, ...config } : config,
        enabled: channelEnabled,
        ...(channelServerAlerts || editingChannel?.server_alerts ? { server_alerts: channelServerAlerts } : {})
      } as Omit<AlertChannel, 'id'>
      if (editingChannel) {
        await updateChannel(editingChannel.id, payload)
      } else {
        await createChannel(payload)
      }
      if (generation !== saveGeneration.current) return
      setShowChannelModal(false)
      resetChannelForm()
    } catch (err) {
      if (generation !== saveGeneration.current) return
      setChannelFormError(describeApiError(err, 'Failed to save channel'))
    } finally {
      if (generation === saveGeneration.current) setSaving(false)
    }
  }

  const handleSaveRule = async () => {
    if (!ruleName.trim()) return
    const channelIds = ruleChannels
    const measured = ruleCondition === 'downtime' ? ruleConsecutive : ruleCondition === 'custom' ? 1 : ruleThreshold
    if (!(measured > 0)) {
      setRuleFormError('Enter a number greater than 0 for the condition.')
      return
    }
    if (channelIds.length === 0) {
      setRuleFormError('Select at least one channel to notify.')
      return
    }
    if (ruleScopeChanged && ruleScopeProblem(ruleScope)) {
      setRuleFormError(ruleScopeProblem(ruleScope))
      return
    }
    const generation = saveGeneration.current
    setSaving(true)
    try {
      // PUT replaces the whole rule: start from the stored rule so an unchanged scope,
      // cooldown, escalation and extra conditions survive the edit.
      const payload = {
        ...(editingRule ?? {}),
        auto_resolve: ruleAutoResolve,
        name: ruleName,
        condition: ruleCondition,
        threshold: ruleThreshold,
        severity: ruleSeverity,
        consecutive: ruleConsecutive,
        duration: ruleDuration,
        enabled: ruleEnabled,
        channels: channelIds,
        ...(ruleScopeChanged ? { scope: buildRuleScope(ruleScope, editingRule?.scope) } : {})
      } as Omit<AlertRule, 'id'>
      if (editingRule) {
        await updateRule(editingRule.id, payload)
      } else {
        await createRule(payload)
      }
      if (generation !== saveGeneration.current) return
      setShowRuleModal(false)
      resetRuleForm()
    } catch (err) {
      if (generation !== saveGeneration.current) return
      setRuleFormError(err instanceof Error ? err.message : 'Failed to save rule')
    } finally {
      if (generation === saveGeneration.current) setSaving(false)
    }
  }

  const stats = {
    totalRules: rules.length,
    activeRules: rules.filter(r => r.enabled).length,
    totalChannels: channels.length,
    activeChannels: channels.filter(c => c.enabled).length,
    activeAlerts: incidents.filter(a => a.status === 'open').length,
    criticalAlerts: incidents.filter(a => a.severity === 'critical' && a.status === 'open').length,
  }

  const filteredRules = rules.filter(rule => {
    const matchesSearch = rule.name.toLowerCase().includes(search.toLowerCase())
    const matchesSeverity = severityFilter === 'all' || rule.severity === severityFilter
    return matchesSearch && matchesSeverity
  })

  const isStored = (key: string) => editingChannel?.type === channelType && isRedacted(editingChannel.config?.[key])
  const storedHint = (key: string, placeholder?: string) => isStored(key) ? 'Saved. Leave empty to keep it.' : placeholder

  const channelValidationMessage = (() => {
    if (!channelName.trim()) return 'Channel name is required.'
    if (channelType === 'webhook' && !channelWebhookUrl.trim() && !isStored('url')) return 'Webhook URL is required.'
    if (channelType === 'slack' && !channelSlackUrl.trim() && !isStored('webhook_url')) return 'Slack webhook URL is required.'
    if (channelType === 'discord' && !channelDiscordUrl.trim() && !isStored('webhook_url')) return 'Discord webhook URL is required.'
    if (channelType === 'pagerduty' && !channelPagerDutyKey.trim() && !isStored('integration_key')) return 'PagerDuty integration key is required.'
    if (channelType === 'email') {
      if (!channelSmtpHost.trim()) return 'SMTP host is required.'
      if (!channelSmtpFrom.trim()) return 'Sender email is required.'
      if (channelEmail.split(',').map(email => email.trim()).filter(Boolean).length === 0) return 'At least one recipient is required.'
    }
    for (const field of generatedChannelFields[channelType] ?? []) {
      if (field.required && !(channelExtra[field.key] ?? '').trim() && !isStored(field.key)) return `${field.label} is required.`
    }
    return ''
  })()

  const isChannelFormValid = channelValidationMessage === ''

  const getSeverityIcon = (severity: Severity) => {
    const Icon = severityConfig[severity].icon
    return <Icon className={`w-5 h-5 ${severityConfig[severity].color}`} />
  }

  const getSeverityBadge = (severity: Severity) => {
    const config = severityConfig[severity]
    const Icon = config.icon
    return (
      <span className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-semibold ${config.bg} ${config.color}`}>
        <Icon className="w-3.5 h-3.5" />
        {config.label}
      </span>
    )
  }

  const rulesUsingDeletedChannel = deletingChannelId === null ? [] :
    rules.filter(rule => rule.channels.includes(deletingChannelId)).map(rule => rule.name)

  const loading = activeTab === 'channels' ? channelsLoading : activeTab === 'rules' ? rulesLoading : false
  const error = activeTab === 'channels' ? channelsError : activeTab === 'rules' ? rulesError : null

  return (<>
    <div className="space-y-8">
      {/* Header */}
      <PageHeader title="Alerts" lore="Divine Warnings" description="Choose when you are alerted, and where the alerts go.">
          <button
            onClick={handleRefresh}
            className={`p-2.5 bg-gray-800 hover:bg-gray-700 text-gray-300 rounded-xl transition-all ${loading ? 'animate-spin' : ''}`}
            aria-label="Refresh"
          >
            <RefreshCw className="w-5 h-5" />
          </button>
          {activeTab === 'rules' && (
            <button
              onClick={handleOpenNewRule}
              hidden={!can('rules:write')}
              className="flex items-center gap-2 px-4 py-2.5 bg-amber-600 hover:bg-amber-500 text-white rounded-xl transition-all font-medium shadow-lg shadow-amber-600/20"
            >
              <Plus className="w-4 h-4" />
              Add Rule
            </button>
          )}
          {activeTab === 'channels' && (
            <button
              onClick={() => { resetChannelForm(); setShowChannelModal(true) }}
              hidden={!can('channels:write')}
              className="flex items-center gap-2 px-4 py-2.5 bg-amber-600 hover:bg-amber-500 text-white rounded-xl transition-all font-medium shadow-lg shadow-amber-600/20"
            >
              <Plus className="w-4 h-4" />
              Add Channel
            </button>
          )}
      </PageHeader>

      {anyFailing && activeTab !== 'channels' && (
        <div role="alert" className="flex flex-wrap items-center gap-3 bg-amber-500/10 border border-amber-500/20 rounded-2xl p-4 text-sm text-amber-300">
          <AlertTriangle className="w-5 h-5 shrink-0" />
          <p className="flex-1 min-w-[12rem]">
            {failingChannels.length === 1
              ? `Channel ${failingChannels[0].name} does not accept notifications.`
              : `${failingChannels.length} channels do not accept notifications.`}
          </p>
          <button onClick={() => setActiveTab('channels')} className="font-medium underline hover:text-amber-200">
            {failingChannels.length === 1 ? 'Show channel' : 'Show channels'}
          </button>
        </div>
      )}

      {/* Stats */}
      <div className="grid grid-cols-2 lg:grid-cols-5 gap-4">
        <div className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl p-5">
          <div className="flex items-center justify-between">
            <div>
              <p className="text-gray-400 text-sm font-medium">Rules</p>
              <p className="text-2xl font-bold text-white mt-1">{stats.totalRules}</p>
            </div>
            <div className="w-10 h-10 bg-gray-800 rounded-xl flex items-center justify-center">
              <Settings className="w-5 h-5 text-gray-400" />
            </div>
          </div>
        </div>

        <div className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl p-5">
          <div className="flex items-center justify-between">
            <div>
              <p className="text-gray-400 text-sm font-medium">Active Rules</p>
              <p className="text-2xl font-bold text-emerald-400 mt-1">{stats.activeRules}</p>
            </div>
            <div className="w-10 h-10 bg-emerald-500/10 rounded-xl flex items-center justify-center">
              <ToggleRight className="w-5 h-5 text-emerald-400" />
            </div>
          </div>
        </div>

        <div className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl p-5">
          <div className="flex items-center justify-between">
            <div>
              <p className="text-gray-400 text-sm font-medium">Channels</p>
              <p className="text-2xl font-bold text-amber-400 mt-1">{stats.totalChannels}</p>
            </div>
            <div className="w-10 h-10 bg-amber-500/10 rounded-xl flex items-center justify-center">
              <Bell className="w-5 h-5 text-amber-400" />
            </div>
          </div>
        </div>

        <div className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl p-5">
          <div className="flex items-center justify-between">
            <div>
              <p className="text-gray-400 text-sm font-medium">Open Incidents</p>
              <p className="text-2xl font-bold text-rose-400 mt-1">{stats.activeAlerts}</p>
            </div>
            <div className="w-10 h-10 bg-rose-500/10 rounded-xl flex items-center justify-center">
              <BellRing className="w-5 h-5 text-rose-400" />
            </div>
          </div>
        </div>

        <div className="bg-gradient-to-br from-gray-900 to-gray-800 border border-gray-700/50 rounded-2xl p-5">
          <div className="flex items-center justify-between">
            <div>
              <p className="text-gray-400 text-sm font-medium">Critical</p>
              <p className="text-2xl font-bold text-rose-500 mt-1">{stats.criticalAlerts}</p>
            </div>
            <div className="w-10 h-10 bg-rose-500/20 rounded-xl flex items-center justify-center">
              <AlertCircle className="w-5 h-5 text-rose-500" />
            </div>
          </div>
        </div>
      </div>

      {/* Tabs */}
      <div className="overflow-x-auto flex items-center gap-2 border-b border-gray-700/50" role="tablist" aria-label="Alerts sections">
        {[
          { id: 'rules' as const, label: 'Alert Rules', count: stats.totalRules },
          { id: 'channels' as const, label: 'Channels', count: stats.totalChannels },
          { id: 'history' as const, label: 'History', count: incidents.length },
        ].map((tab) => (
          <button
            key={tab.id}
            onClick={() => setActiveTab(tab.id)}
            role="tab"
            aria-selected={activeTab === tab.id}
            aria-controls={`alerts-panel-${tab.id}`}
            id={`alerts-tab-${tab.id}`}
            className={`px-6 py-3 shrink-0 font-medium text-sm transition-all border-b-2 flex items-center gap-2 ${
              activeTab === tab.id
                ? 'text-amber-400 border-amber-400'
                : 'text-gray-400 border-transparent hover:text-white'
            }`}
          >
            {tab.label}
            <span className={`px-2 py-0.5 rounded-full text-xs ${
              activeTab === tab.id ? 'bg-amber-500/10 text-amber-400' : 'bg-gray-800 text-gray-400'
            }`}>
              {tab.count}
            </span>
          </button>
        ))}
      </div>

      {actionError && (
        <p role="alert" className="bg-rose-500/10 border border-rose-500/20 rounded-2xl p-4 text-sm text-rose-400">{actionError}</p>
      )}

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

      {/* Search & Filter */}
      {activeTab === 'rules' && (
        <div className="flex flex-col sm:flex-row items-stretch sm:items-center gap-4">
          <div className="relative flex-1 max-w-md">
            <Search className="absolute left-4 top-1/2 -translate-y-1/2 w-4 h-4 text-gray-500" />
            <input
              type="text"
              placeholder="Search alert rules..."
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              className="w-full bg-gray-900 border border-gray-700/50 rounded-xl pl-11 pr-4 py-3 text-sm text-white placeholder:text-gray-500 focus:outline-none focus:border-amber-500/50 transition-colors"
            />
          </div>
          <div className="relative">
            <Filter className="absolute left-3 top-1/2 -translate-y-1/2 w-4 h-4 text-gray-500" />
            <select
              value={severityFilter}
              onChange={(e) => setSeverityFilter(e.target.value)}
              className="bg-gray-900 border border-gray-700/50 rounded-xl pl-10 pr-8 py-3 text-sm text-white focus:outline-none focus:border-amber-500/50 appearance-none cursor-pointer"
            >
              <option value="all">All Severities</option>
              <option value="critical">Critical</option>
              <option value="warning">Warning</option>
              <option value="info">Info</option>
            </select>
            <ChevronDown className="absolute right-3 top-1/2 -translate-y-1/2 w-4 h-4 text-gray-500 pointer-events-none" />
          </div>
        </div>
      )}

      {/* Content */}
      {activeTab === 'rules' && (
        <div className="bg-gradient-to-br from-gray-900 to-gray-800/50 border border-gray-700/50 rounded-2xl overflow-x-auto" role="tabpanel" id="alerts-panel-rules" aria-labelledby="alerts-tab-rules">
          {rules.length === 0 && (rulesLoading || rulesError) ? (
            <p className="text-center py-16 text-gray-400">{rulesLoading ? 'Loading alert rules…' : 'The alert rules could not be loaded.'}</p>
          ) : filteredRules.length === 0 ? (
            <div className="text-center py-16">
              <Settings className="w-12 h-12 text-gray-600 mx-auto mb-4" />
              <h3 className="text-lg font-semibold text-white mb-2">{rules.length > 0 ? 'No rules match your search' : 'No alert rules yet'}</h3>
              <p className="text-gray-400 mb-4">{rules.length > 0 ? 'Try another name or severity' : 'Create your first alert rule to get notified when issues occur'}</p>
              <button
                onClick={handleOpenNewRule}
                hidden={!can('rules:write') || rules.length > 0}
                className="px-4 py-2 bg-amber-600 hover:bg-amber-500 text-white rounded-lg transition-colors"
              >
                Create Rule
              </button>
            </div>
          ) : (
            <table className="w-full">
              <thead className="bg-gray-800/50">
                <tr>
                  <th className="text-left text-xs font-semibold text-gray-400 uppercase tracking-wider px-6 py-4">Rule</th>
                  <th className="text-left text-xs font-semibold text-gray-400 uppercase tracking-wider px-6 py-4">Condition</th>
                  <th className="text-left text-xs font-semibold text-gray-400 uppercase tracking-wider px-6 py-4">Severity</th>
                  <th className="text-left text-xs font-semibold text-gray-400 uppercase tracking-wider px-6 py-4">Channels</th>
                  <th className="text-left text-xs font-semibold text-gray-400 uppercase tracking-wider px-6 py-4">Status</th>
                  <th className="text-right text-xs font-semibold text-gray-400 uppercase tracking-wider px-6 py-4">Actions</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-gray-700/50">
                {filteredRules.map((rule) => (
                  <tr key={rule.id} className="hover:bg-gray-800/30 transition-colors group">
                    <td className="px-6 py-4">
                      <div>
                        <p className="font-semibold text-white">{rule.name}<ConfigFileBadge id={rule.id} changes="untilRestart" /></p>
                        {rule.created_at && (
                          <p className="text-xs text-gray-500 mt-1">Created: {formatDate(rule.created_at)}</p>
                        )}
                      </div>
                    </td>
                    <td className="px-6 py-4">
                      <span className="text-gray-400 text-sm">{describeRule(rule)}</span>
                    </td>
                    <td className="px-6 py-4">
                      {getSeverityBadge(rule.severity as Severity)}
                    </td>
                    <td className="px-6 py-4">
                      <div className="flex gap-1.5 flex-wrap">
                        {rule.channels.map(channelId => {
                          const channel = channels.find(c => c.id === channelId)
                          if (!channel && !channelsLoading && !channelsError) {
                            return (
                              <span key={channelId} title="This rule sends nothing here. Edit the rule and choose another channel." className="px-2.5 py-1 bg-rose-500/10 text-rose-400 text-xs rounded-lg font-medium">
                                Deleted channel
                              </span>
                            )
                          }
                          return (
                            <span key={channelId} className="px-2.5 py-1 bg-gray-800 text-gray-400 text-xs rounded-lg font-medium">
                              {channel?.name || channelId}
                            </span>
                          )
                        })}
                      </div>
                    </td>
                    <td className="px-6 py-4">
                      <button
                        onClick={() => handleToggleRule(rule.id, rule.enabled)}
                        hidden={!can('rules:write')}
                        role="switch"
                        aria-checked={rule.enabled}
                        aria-label={`${rule.enabled ? 'Disable' : 'Enable'} rule ${rule.name}`}
                        className={`relative inline-flex h-6 w-11 items-center rounded-full transition-colors ${
                          rule.enabled ? 'bg-emerald-500' : 'bg-gray-700'
                        }`}
                      >
                        <span
                          className={`inline-block h-4 w-4 transform rounded-full bg-white transition-transform ${
                            rule.enabled ? 'translate-x-6' : 'translate-x-1'
                          }`}
                        />
                      </button>
                    </td>
                    <td className="px-6 py-4">
                      <div className="flex items-center justify-end gap-1">
                        <button
                          onClick={() => handleOpenEditRule(rule)}
                          className="p-2 text-gray-400 hover:text-white hover:bg-gray-700 rounded-lg transition-colors"
                          aria-label={`Edit rule ${rule.name}`}
                          hidden={!can('rules:write')}
                          title="Edit"
                        >
                          <Edit className="w-4 h-4" />
                        </button>
                        <button
                          onClick={() => handleDeleteRule(rule.id)}
                          className="p-2 text-gray-400 hover:text-rose-400 hover:bg-rose-500/10 rounded-lg transition-colors"
                          aria-label={`Delete rule`}
                          hidden={!can('rules:write')}
                          title="Delete"
                        >
                          <Trash2 className="w-4 h-4" />
                        </button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      )}

      {activeTab === 'channels' && (
        <div className="grid grid-cols-1 md:grid-cols-2 gap-4" role="tabpanel" id="alerts-panel-channels" aria-labelledby="alerts-tab-channels">
          {channels.map((channel) => {
            const config = channelConfig[channel.type as ChannelType] || channelConfig.webhook
            const Icon = config.icon
            const failing = failingChannels.includes(channel)
            return (
              <div key={channel.id} className="bg-gradient-to-br from-gray-900 to-gray-800/50 border border-gray-700/50 rounded-2xl p-5 hover:border-gray-600 transition-all group">
                <div className="flex items-start justify-between">
                  <div className="flex items-center gap-4">
                    <div className={`w-12 h-12 rounded-xl flex items-center justify-center ${config.bg}`}>
                      <Icon className={`w-6 h-6 ${config.color}`} />
                    </div>
                    <div>
                      <p className="font-semibold text-white">{channel.name}<ConfigFileBadge id={channel.id} changes="untilRestart" /></p>
                      <p className="text-sm text-gray-500 uppercase tracking-wider mt-0.5">{config.label}</p>
                      <p className="text-xs text-gray-400 mt-1">
                        {channelSummary(channel.config)}
                      </p>
                      {channel.server_alerts && <p className="text-xs text-gray-500 mt-1">Also reports server problems</p>}
                    </div>
                  </div>
                  <div className="flex items-center gap-2">
                    <span className={`px-2.5 py-1 rounded-lg text-xs font-semibold ${
                      failing ? 'bg-amber-500/10 text-amber-400' : channel.enabled ? 'bg-emerald-500/10 text-emerald-400' : 'bg-gray-800 text-gray-500'
                    }`}>
                      {failing ? 'Not delivering' : channel.enabled ? 'Active' : 'Disabled'}
                    </span>
                  </div>
                </div>

                {failing && channel.delivery?.failing_since && (
                  <div className="mt-4 p-3 rounded-lg text-sm bg-amber-500/10 text-amber-300">
                    <p className="font-medium">
                      Not accepted since {formatDateTime(channel.delivery.failing_since)}
                      {channel.delivery.last_error && `: ${channel.delivery.last_error}`}
                    </p>
                    <p className="mt-1 text-amber-300/80">
                      {waiting(channel.delivery.pending)}. AnubisWatch keeps trying for up to 24 hours and sends the latest state once the channel answers.
                    </p>
                  </div>
                )}

                {testResult?.id === channel.id && (
                  <div className={`mt-4 p-3 rounded-lg text-sm ${
                    testResult.success ? 'bg-emerald-500/10 text-emerald-400' : 'bg-rose-500/10 text-rose-400'
                  }`}>
                    {testResult.message}
                  </div>
                )}

                <div className="mt-4 pt-4 border-t border-gray-700/50 flex justify-end gap-1">
                  <button
                    onClick={() => handleTestChannel(channel.id)}
                    disabled={testingChannel === channel.id}
                    className="p-2 text-gray-400 hover:text-white hover:bg-gray-700 rounded-lg transition-colors disabled:opacity-50"
                    aria-label={`Test channel ${channel.name}`}
                    hidden={!can('channels:write')}
                    title="Test"
                  >
                    {testingChannel === channel.id ? <Loader2 className="w-4 h-4 animate-spin" /> : <TestTube className="w-4 h-4" />}
                  </button>
                  <button
                    onClick={() => handleToggleChannel(channel.id, channel.enabled)}
                    hidden={!can('channels:write')}
                    className="p-2 text-gray-400 hover:text-white hover:bg-gray-700 rounded-lg transition-colors"
                    aria-label={channel.enabled ? `Disable ${channel.name}` : `Enable ${channel.name}`}
                    title={channel.enabled ? 'Disable' : 'Enable'}
                  >
                    <ToggleRight className={`w-4 h-4 ${channel.enabled ? 'text-emerald-400' : ''}`} />
                  </button>
                  <button
                    onClick={() => handleOpenEditChannel(channel)}
                    className="p-2 text-gray-400 hover:text-white hover:bg-gray-700 rounded-lg transition-colors"
                    aria-label={`Edit channel ${channel.name}`}
                    hidden={!can('channels:write')}
                    title="Edit"
                  >
                    <Edit className="w-4 h-4" />
                  </button>
                  <button
                    onClick={() => handleDeleteChannel(channel.id)}
                    className="p-2 text-gray-400 hover:text-rose-400 hover:bg-rose-500/10 rounded-lg transition-colors"
                    aria-label={`Delete channel ${channel.name}`}
                    hidden={!can('channels:write')}
                    title="Delete"
                  >
                    <Trash2 className="w-4 h-4" />
                  </button>
                </div>
              </div>
            )
          })}
          <button
            onClick={() => { resetChannelForm(); setShowChannelModal(true) }}
            hidden={!can('channels:write')}
            className="bg-gradient-to-br from-gray-900 to-gray-800/50 border border-dashed border-gray-700/50 rounded-2xl p-6 flex flex-col items-center justify-center gap-4 hover:border-amber-500 transition-all text-gray-500 min-h-[180px]"
          >
            <div className="w-14 h-14 rounded-full bg-gray-800 flex items-center justify-center">
              <Plus className="w-7 h-7" />
            </div>
            <div className="text-center">
              <p className="font-medium text-white">Add Channel</p>
              <p className="text-sm text-gray-500 mt-1">Configure new notification channel</p>
            </div>
          </button>
        </div>
      )}

      {activeTab === 'history' && (
        <div className="bg-gradient-to-br from-gray-900 to-gray-800/50 border border-gray-700/50 rounded-2xl overflow-x-auto" role="tabpanel" id="alerts-panel-history" aria-labelledby="alerts-tab-history">
          {incidentsLoading ? (
            <div className="flex items-center justify-center py-16" role="status" aria-label="Loading alert history">
              <div className="w-8 h-8 border-2 border-amber-500/30 border-t-amber-500 rounded-full animate-spin" />
            </div>
          ) : incidentsError ? (
            <div className="text-center py-16">
              <AlertCircle className="w-12 h-12 text-rose-500 mx-auto mb-4" />
              <p className="text-gray-400">{incidentsError}</p>
            </div>
          ) : incidents.length === 0 ? (
            <div className="text-center py-16">
              <Bell className="w-12 h-12 text-gray-600 mx-auto mb-4" />
              <h3 className="text-lg font-semibold text-white mb-2">No alert history yet</h3>
              <p className="text-gray-400">Triggered alerts will appear here</p>
            </div>
          ) : (
            <table className="w-full">
              <thead className="bg-gray-800/50">
                <tr>
                  <th className="text-left text-xs font-semibold text-gray-400 uppercase tracking-wider px-6 py-4">Alert</th>
                  <th className="text-left text-xs font-semibold text-gray-400 uppercase tracking-wider px-6 py-4">Monitor</th>
                  <th className="text-left text-xs font-semibold text-gray-400 uppercase tracking-wider px-6 py-4">Severity</th>
                  <th className="text-left text-xs font-semibold text-gray-400 uppercase tracking-wider px-6 py-4">Status</th>
                  <th className="text-left text-xs font-semibold text-gray-400 uppercase tracking-wider px-6 py-4">Triggered</th>
                  <th className="text-right text-xs font-semibold text-gray-400 uppercase tracking-wider px-6 py-4">Actions</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-gray-700/50">
                {incidents.map((alert) => (
                  <tr key={alert.id} className="hover:bg-gray-800/30 transition-colors">
                    <td className="px-6 py-4">
                      <div className="flex items-center gap-3">
                        {getSeverityIcon(alert.severity)}
                        <div>
                          <p className="font-semibold text-white">{rules.find(r => r.id === alert.rule_id)?.name ?? alert.rule_id}</p>
                          <p className="text-xs text-gray-500 mt-0.5">{alert.id}</p>
                        </div>
                      </div>
                    </td>
                    <td className="px-6 py-4">
                      <Link to={monitorLink(alert)} className="text-gray-300 hover:text-amber-400">{alert.soul_name || alert.soul_id}</Link>
                    </td>
                    <td className="px-6 py-4">
                      {getSeverityBadge(alert.severity)}
                    </td>
                    <td className="px-6 py-4">
                      <span className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-semibold ${
                        alert.status === 'open' ? 'bg-rose-500/10 text-rose-400' :
                        alert.status === 'resolved' ? 'bg-emerald-500/10 text-emerald-400' :
                        'bg-amber-500/10 text-amber-400'
                      }`}>
                        <span className={`w-1.5 h-1.5 rounded-full ${
                          alert.status === 'open' ? 'bg-rose-500' :
                          alert.status === 'resolved' ? 'bg-emerald-500' :
                          'bg-amber-500'
                        }`} />
                        {alert.status.charAt(0).toUpperCase() + alert.status.slice(1)}
                      </span>
                    </td>
                    <td className="px-6 py-4">
                      <span className="text-gray-400 text-sm">{formatDateTime(alert.started_at)}</span>
                    </td>
                    <td className="px-6 py-4">
                      <div className="flex items-center justify-end gap-2">
                        {alert.status === 'open' && (
                          <button
                            onClick={() => void act('Could not acknowledge the incident', () => acknowledgeIncident(alert.id))}
                            hidden={!can('rules:write')}
                            className="flex items-center gap-2 px-3 py-1.5 bg-emerald-500/10 text-emerald-400 rounded-lg text-sm font-medium hover:bg-emerald-500/20 transition-colors"
                          >
                            <Check className="w-4 h-4" />
                            Acknowledge
                          </button>
                        )}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      )}

      {/* Channel Modal */}
      {showChannelModal && (
        <div
          className="fixed inset-0 bg-black/50 backdrop-blur-sm flex items-center justify-center z-50"
          role="dialog"
          aria-modal="true"
          aria-labelledby="channel-modal-title"
          onKeyDown={(e) => { if (e.key === 'Escape') { setShowChannelModal(false); resetChannelForm() } }}
        >
          <div className="bg-gray-900 border border-gray-700/50 rounded-2xl w-full max-w-lg max-h-[90vh] overflow-y-auto">
            <div className="flex items-center justify-between p-6 border-b border-gray-700/50">
              <div>
                <h2 id="channel-modal-title" className="text-xl font-semibold text-white">{editingChannel ? 'Edit Notification Channel' : 'Add Notification Channel'}</h2>
                <p className="text-sm text-gray-400 mt-1">Where alerts will be sent</p>
              </div>
              <button onClick={() => { setShowChannelModal(false); resetChannelForm() }} className="p-2 text-gray-400 hover:text-white rounded-lg hover:bg-gray-800 transition-colors" aria-label="Close dialog">
                <X className="w-5 h-5" />
              </button>
            </div>

            <div className="p-6 space-y-5">
              <div>
                <label htmlFor="channel-name" className="block text-sm font-medium text-gray-300 mb-2">Name</label>
                <input
                  id="channel-name"
                  autoFocus
                  type="text"
                  value={channelName}
                  onChange={(e) => setChannelName(e.target.value)}
                  placeholder="e.g., Ops Slack"
                  className="w-full bg-gray-950 border border-gray-700/50 rounded-xl px-4 py-3 text-white placeholder:text-gray-500 focus:outline-none focus:border-amber-500/50"
                />
              </div>

              <div>
                <label className="block text-sm font-medium text-gray-300 mb-3">Type</label>
                <div className="grid grid-cols-3 gap-3">
                  {([
                    { value: 'webhook' as ChannelType, label: 'Webhook' },
                    { value: 'slack' as ChannelType, label: 'Slack' },
                    { value: 'email' as ChannelType, label: 'Email' },
                    { value: 'discord' as ChannelType, label: 'Discord' },
                    { value: 'pagerduty' as ChannelType, label: 'PagerDuty' },
                    { value: 'telegram' as ChannelType, label: 'Telegram' },
                    { value: 'opsgenie' as ChannelType, label: 'OpsGenie' },
                    { value: 'ntfy' as ChannelType, label: 'ntfy' },
                    { value: 'sms' as ChannelType, label: 'SMS' },
                  ]).map((t) => (
                    <button
                      key={t.value}
                      onClick={() => { setChannelType(t.value); setChannelFormError(null) }}
                      aria-pressed={channelType === t.value}
                      className={`p-3 rounded-xl text-sm font-medium transition-all ${
                        channelType === t.value
                          ? 'bg-amber-500/10 border-2 border-amber-500 text-amber-400'
                          : 'bg-gray-950 border border-gray-700/50 text-gray-400 hover:border-gray-600'
                      }`}
                    >
                      {t.label}
                    </button>
                  ))}
                </div>
              </div>

              {channelType === 'webhook' && (
                <div>
                  <label htmlFor="channel-webhook-url" className="block text-sm font-medium text-gray-300 mb-2">Webhook URL</label>
                  <input
                    id="channel-webhook-url"
                    type="url"
                    value={channelWebhookUrl}
                    onChange={(e) => setChannelWebhookUrl(e.target.value)}
                    placeholder={storedHint('url', 'https://example.com/webhook')}
                    className="w-full bg-gray-950 border border-gray-700/50 rounded-xl px-4 py-3 text-white placeholder:text-gray-500 focus:outline-none focus:border-amber-500/50"
                  />
                </div>
              )}

              {channelType === 'slack' && (
                <div>
                  <label htmlFor="channel-slack-url" className="block text-sm font-medium text-gray-300 mb-2">Slack Webhook URL</label>
                  <input
                    id="channel-slack-url"
                    type="url"
                    value={channelSlackUrl}
                    onChange={(e) => setChannelSlackUrl(e.target.value)}
                    placeholder={storedHint('webhook_url', 'https://hooks.slack.com/services/...')}
                    className="w-full bg-gray-950 border border-gray-700/50 rounded-xl px-4 py-3 text-white placeholder:text-gray-500 focus:outline-none focus:border-amber-500/50"
                  />
                </div>
              )}

              {channelType === 'email' && (
                <div className="space-y-4">
                  <div>
                    <label htmlFor="channel-smtp-host" className="block text-sm font-medium text-gray-300 mb-2">SMTP Host</label>
                    <input
                      id="channel-smtp-host"
                      type="text"
                      value={channelSmtpHost}
                      onChange={(e) => setChannelSmtpHost(e.target.value)}
                      placeholder="smtp.example.com"
                      className="w-full bg-gray-950 border border-gray-700/50 rounded-xl px-4 py-3 text-white placeholder:text-gray-500 focus:outline-none focus:border-amber-500/50"
                    />
                  </div>
                  <div className="grid grid-cols-2 gap-4">
                    <div>
                      <label htmlFor="channel-smtp-port" className="block text-sm font-medium text-gray-300 mb-2">SMTP Port</label>
                      <input
                        id="channel-smtp-port"
                        type="number"
                        value={channelSmtpPort}
                        onChange={(e) => setChannelSmtpPort(e.target.value)}
                        min={1}
                        className="w-full bg-gray-950 border border-gray-700/50 rounded-xl px-4 py-3 text-white focus:outline-none focus:border-amber-500/50"
                      />
                    </div>
                    <div>
                      <label htmlFor="channel-smtp-from" className="block text-sm font-medium text-gray-300 mb-2">From</label>
                      <input
                        id="channel-smtp-from"
                        type="email"
                        value={channelSmtpFrom}
                        onChange={(e) => setChannelSmtpFrom(e.target.value)}
                        placeholder="alerts@example.com"
                        className="w-full bg-gray-950 border border-gray-700/50 rounded-xl px-4 py-3 text-white placeholder:text-gray-500 focus:outline-none focus:border-amber-500/50"
                      />
                    </div>
                  </div>
                  <div>
                    <label htmlFor="channel-recipients" className="block text-sm font-medium text-gray-300 mb-2">Recipients</label>
                    <input
                      id="channel-recipients"
                      type="text"
                      value={channelEmail}
                      onChange={(e) => setChannelEmail(e.target.value)}
                      placeholder="ops@example.com, oncall@example.com"
                      className="w-full bg-gray-950 border border-gray-700/50 rounded-xl px-4 py-3 text-white placeholder:text-gray-500 focus:outline-none focus:border-amber-500/50"
                    />
                  </div>
                </div>
              )}

              {channelType === 'discord' && (
                <div>
                  <label htmlFor="channel-discord-url" className="block text-sm font-medium text-gray-300 mb-2">Discord Webhook URL</label>
                  <input
                    id="channel-discord-url"
                    type="url"
                    value={channelDiscordUrl}
                    onChange={(e) => setChannelDiscordUrl(e.target.value)}
                    placeholder={storedHint('webhook_url', 'https://discord.com/api/webhooks/...')}
                    className="w-full bg-gray-950 border border-gray-700/50 rounded-xl px-4 py-3 text-white placeholder:text-gray-500 focus:outline-none focus:border-amber-500/50"
                  />
                </div>
              )}

              {channelType === 'pagerduty' && (
                <div>
                  <label htmlFor="channel-pagerduty-key" className="block text-sm font-medium text-gray-300 mb-2">Integration Key</label>
                  <input
                    id="channel-pagerduty-key"
                    type="password"
                    value={channelPagerDutyKey}
                    onChange={(e) => setChannelPagerDutyKey(e.target.value)}
                    placeholder={storedHint('integration_key', 'PagerDuty Events API key')}
                    className="w-full bg-gray-950 border border-gray-700/50 rounded-xl px-4 py-3 text-white placeholder:text-gray-500 focus:outline-none focus:border-amber-500/50"
                  />
                </div>
              )}

              {(generatedChannelFields[channelType] ?? []).map((field) => (
                <div key={`${channelType}-${field.key}`}>
                  <label htmlFor={`channel-field-${field.key}`} className="block text-sm font-medium text-gray-300 mb-2">
                    {field.label}{field.required ? '' : ' (optional)'}
                  </label>
                  {field.options ? (
                    <select
                      id={`channel-field-${field.key}`}
                      value={channelExtra[field.key] ?? (field.required ? '' : field.options[0])}
                      onChange={(e) => setChannelExtra(current => ({ ...current, [field.key]: e.target.value }))}
                      className="w-full bg-gray-950 border border-gray-700/50 rounded-xl px-4 py-3 text-white focus:outline-none focus:border-amber-500/50"
                    >
                      {field.required && <option value="">Select…</option>}
                      {field.options.map(option => <option key={option} value={option}>{option}</option>)}
                    </select>
                  ) : (
                    <input
                      id={`channel-field-${field.key}`}
                      type={field.secret ? 'password' : 'text'}
                      autoComplete="off"
                      value={channelExtra[field.key] ?? ''}
                      onChange={(e) => setChannelExtra(current => ({ ...current, [field.key]: e.target.value }))}
                      placeholder={storedHint(field.key, field.placeholder)}
                      className="w-full bg-gray-950 border border-gray-700/50 rounded-xl px-4 py-3 text-white placeholder:text-gray-500 focus:outline-none focus:border-amber-500/50"
                    />
                  )}
                </div>
              ))}

              <label className="flex items-center gap-3 cursor-pointer">
                <input
                  type="checkbox"
                  checked={channelEnabled}
                  onChange={(e) => setChannelEnabled(e.target.checked)}
                  className="w-5 h-5 rounded border-gray-600 bg-gray-800 text-emerald-500 focus:ring-emerald-500"
                />
                <span className="text-sm text-gray-300">Enabled</span>
              </label>

              {ownsServers(user) && (
                <label className="flex items-start gap-3 cursor-pointer">
                  <input
                    type="checkbox"
                    checked={channelServerAlerts}
                    onChange={(e) => setChannelServerAlerts(e.target.checked)}
                    className="mt-0.5 w-5 h-5 shrink-0 rounded border-gray-600 bg-gray-800 text-emerald-500 focus:ring-emerald-500"
                  />
                  <span className="text-sm text-gray-300">
                    Also report server problems
                    <span className="block text-xs text-gray-500">When an AnubisWatch server itself runs low on memory. Needs no alert rule.</span>
                  </span>
                </label>
              )}

              {channelFormError && (
                <div className="rounded-xl border border-rose-500/30 bg-rose-500/10 px-4 py-3 text-sm text-rose-300">
                  {channelFormError}
                </div>
              )}
            </div>

            <div className="flex items-center justify-end gap-3 p-6 border-t border-gray-700/50">
              {editingChannel && channelValidationMessage && (
                <p className="mr-auto text-sm text-amber-400">{channelValidationMessage}</p>
              )}
              <button onClick={() => { setShowChannelModal(false); resetChannelForm() }} className="px-5 py-2.5 text-gray-400 hover:text-white transition-colors">Cancel</button>
              <button
                onClick={handleSaveChannel}
                disabled={saving || !isChannelFormValid}
                className="px-5 py-2.5 bg-amber-600 hover:bg-amber-500 disabled:opacity-50 disabled:cursor-not-allowed text-white rounded-xl transition-colors font-medium"
              >
                {saving ? 'Saving...' : editingChannel ? 'Save Channel' : 'Add Channel'}
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Rule Modal */}
      {showRuleModal && (
        <div
          className="fixed inset-0 bg-black/50 backdrop-blur-sm flex items-center justify-center z-50"
          role="dialog"
          aria-modal="true"
          aria-labelledby="rule-modal-title"
          onKeyDown={(e) => { if (e.key === 'Escape') { setShowRuleModal(false); resetRuleForm() } }}
        >
          <div className="bg-gray-900 border border-gray-700/50 rounded-2xl w-full max-w-lg max-h-[90vh] overflow-y-auto">
            <div className="flex items-center justify-between p-6 border-b border-gray-700/50">
              <div>
                <h2 id="rule-modal-title" className="text-xl font-semibold text-white">{editingRule ? 'Edit Alert Rule' : 'Add Alert Rule'}</h2>
                <p className="text-sm text-gray-400 mt-1">Define when to trigger alerts</p>
              </div>
              <button onClick={() => { setShowRuleModal(false); resetRuleForm() }} className="p-2 text-gray-400 hover:text-white rounded-lg hover:bg-gray-800 transition-colors" aria-label="Close dialog">
                <X className="w-5 h-5" />
              </button>
            </div>

            <div className="p-6 space-y-5">
              <div>
                <label htmlFor="rule-name" className="block text-sm font-medium text-gray-300 mb-2">Name</label>
                <input
                  id="rule-name"
                  autoFocus
                  type="text"
                  value={ruleName}
                  onChange={(e) => setRuleName(e.target.value)}
                  placeholder="e.g., Any service down"
                  className="w-full bg-gray-950 border border-gray-700/50 rounded-xl px-4 py-3 text-white placeholder:text-gray-500 focus:outline-none focus:border-amber-500/50"
                />
              </div>

              <div>
                <label htmlFor="rule-condition" className="block text-sm font-medium text-gray-300 mb-2">Alert when</label>
                <select
                  id="rule-condition"
                  value={ruleCondition}
                  onChange={(e) => {
                    // Only a rule that already has a custom condition offers it.
                    if (e.target.value === 'custom') setRuleCondition('custom')
                    else changeRuleCondition(e.target.value as EditableCondition)
                  }}
                  className="w-full bg-gray-950 border border-gray-700/50 rounded-xl px-4 py-3 text-white focus:outline-none focus:border-amber-500/50"
                >
                  {editingRule?.condition === 'custom' && <option value="custom">{describeRule(editingRule)}</option>}
                  {editableConditions.map((condition) => (
                    <option key={condition.value} value={condition.value}>{condition.label}</option>
                  ))}
                </select>
                <p className="mt-2 text-xs text-gray-500">
                  {ruleCondition === 'custom'
                    ? 'Set through the API or a config file. It is kept as it is unless you choose another.'
                    : editableConditions.find((condition) => condition.value === ruleCondition)?.help}
                </p>
              </div>

              {ruleCondition !== 'custom' && (
              <div className="grid grid-cols-2 gap-4">
                {ruleCondition === 'downtime' && (
                  <RuleNumber id="rule-consecutive" label="Failed checks in a row" value={ruleConsecutive} onChange={setRuleConsecutive} />
                )}
                {ruleCondition === 'response_time' && (
                  <RuleNumber id="rule-threshold" label="Slower than (ms)" value={ruleThreshold} onChange={setRuleThreshold} />
                )}
                {ruleCondition === 'ssl_expiry' && (
                  <RuleNumber id="rule-threshold" label="Days left" value={ruleThreshold} onChange={setRuleThreshold} />
                )}
                {ruleCondition === 'error_rate' && (
                  <>
                    <RuleNumber id="rule-threshold" label="Failed checks (%)" value={ruleThreshold} max={100} onChange={setRuleThreshold} />
                    <RuleNumber id="rule-duration" label="Within (seconds)" value={ruleDuration} onChange={setRuleDuration} />
                  </>
                )}
              </div>
              )}

              <RuleScopeFields scope={ruleScope} onChange={(scope) => { setRuleScope(scope); setRuleScopeChanged(true) }} />

              <div>
                <label className="block text-sm font-medium text-gray-300 mb-3">Severity</label>
                <div className="grid grid-cols-3 gap-3">
                  {([
                    { value: 'critical' as Severity, label: 'Critical', color: 'text-rose-400 bg-rose-500/10' },
                    { value: 'warning' as Severity, label: 'Warning', color: 'text-amber-400 bg-amber-500/10' },
                    { value: 'info' as Severity, label: 'Info', color: 'text-blue-400 bg-blue-500/10' },
                  ]).map((s) => (
                    <button
                      key={s.value}
                      onClick={() => setRuleSeverity(s.value)}
                      aria-pressed={ruleSeverity === s.value}
                      className={`p-3 rounded-xl text-sm font-medium transition-all ${
                        ruleSeverity === s.value
                          ? `${s.color} border-2 border-current`
                          : 'bg-gray-950 border border-gray-700/50 text-gray-400 hover:border-gray-600'
                      }`}
                    >
                      {s.label}
                    </button>
                  ))}
                </div>
              </div>

              <label className="flex items-center gap-3 cursor-pointer">
                <input
                  type="checkbox"
                  checked={ruleEnabled}
                  onChange={(e) => setRuleEnabled(e.target.checked)}
                  className="w-5 h-5 rounded border-gray-600 bg-gray-800 text-emerald-500 focus:ring-emerald-500"
                />
                <span className="text-sm text-gray-300">Enabled</span>
              </label>

              <label className="flex items-center gap-3 cursor-pointer">
                <input
                  type="checkbox"
                  checked={ruleAutoResolve}
                  onChange={(e) => setRuleAutoResolve(e.target.checked)}
                  className="w-5 h-5 rounded border-gray-600 bg-gray-800 text-emerald-500 focus:ring-emerald-500"
                />
                <span className="text-sm text-gray-300">Resolve incidents automatically when the monitor recovers</span>
              </label>

              <fieldset>
                <legend className="block text-sm font-medium text-gray-300 mb-2">Notify channels</legend>
                {channels.length === 0 ? (
                  <p className="text-sm text-gray-500">Create a channel first.</p>
                ) : (
                  <div className="space-y-2">
                    {channels.map(channel => (
                      <label key={channel.id} className="flex items-center gap-3 cursor-pointer">
                        <input
                          type="checkbox"
                          checked={ruleChannels.includes(channel.id)}
                          onChange={() => toggleRuleChannel(channel.id)}
                          className="w-4 h-4 rounded border-gray-600 bg-gray-800 text-amber-500 focus:ring-amber-500"
                        />
                        <span className="text-sm text-gray-300">{channel.name}</span>
                        <span className="text-xs text-gray-500">{channel.type}{channel.enabled ? '' : ' · disabled'}</span>
                      </label>
                    ))}
                  </div>
                )}
              </fieldset>

              {ruleFormError && (
                <div className="rounded-xl border border-rose-500/30 bg-rose-500/10 px-4 py-3 text-sm text-rose-300">
                  {ruleFormError}
                </div>
              )}
            </div>

            <div className="flex items-center justify-end gap-3 p-6 border-t border-gray-700/50">
              <button onClick={() => { setShowRuleModal(false); resetRuleForm() }} className="px-5 py-2.5 text-gray-400 hover:text-white transition-colors">Cancel</button>
              <button
                onClick={handleSaveRule}
                disabled={saving || !ruleName.trim() || ruleChannels.length === 0}
                className="px-5 py-2.5 bg-amber-600 hover:bg-amber-500 disabled:opacity-50 disabled:cursor-not-allowed text-white rounded-xl transition-colors font-medium"
              >
                {saving ? 'Saving...' : editingRule ? 'Save Rule' : 'Add Rule'}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  
      <ConfirmDialog
        open={deletingChannelId !== null}
        title="Delete Alert Channel"
        message={<>
          Are you sure you want to delete this alert channel? This action cannot be undone.
          {rulesUsingDeletedChannel.length > 0 && <> These rules will no longer send alerts to it: <strong>{rulesUsingDeletedChannel.join(', ')}</strong>.</>}
        </>}
        confirmLabel="Delete"
        onConfirm={handleConfirmDeleteChannel}
        onCancel={() => setDeletingChannelId(null)}
      />

      <ConfirmDialog
        open={deletingRuleId !== null}
        title="Delete Alert Rule"
        message={<>Are you sure you want to delete this alert rule? This action cannot be undone.</>}
        confirmLabel="Delete"
        onConfirm={handleConfirmDeleteRule}
        onCancel={() => setDeletingRuleId(null)}
      />
    </>
  )
}
