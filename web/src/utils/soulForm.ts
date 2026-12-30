import type { DnsRecordType, HttpMethod, Soul } from '../api/client'

export type SoulType = Soul['type']

export type SoulFormData = {
  name: string
  type: SoulType
  target: string
  enabled: boolean
  weight: number
  timeout: number
  tags: string[]
  httpMethod: string
  httpValidStatus: string
  httpFollowRedirects: boolean
  httpHeaders: Array<{ name: string; value: string }>
  httpBodyContains: string
  tcpSend: string
  tcpExpectRegex: string
  tcpProtocol: '' | 'postgres' | 'mysql'
  udpSendHex: string
  udpExpectContains: string
  dnsRecordType: string
  dnsExpected: string
  icmpCount: number
  icmpInterval: number
  icmpMaxLossPercent: number
  smtpStartTLS: boolean
  smtpBannerContains: string
  imapTLS: boolean
  imapMailbox: string
  imapUsername: string
  imapPassword: string
  grpcService: string
  grpcTLS: boolean
  websocketPingCheck: boolean
  websocketSend: string
  websocketExpectContains: string
  tlsExpiryWarnDays: number
  tlsExpiryCriticalDays: number
  /** Heartbeat grace in seconds; 0 = server default (half the interval). */
  heartbeatGrace: number
  /** Heartbeat soul is a host agent: watch the server's CPU, memory and disk. */
  agentEnabled: boolean
  /** Percent thresholds; 0 turns a level off. */
  agentCpuWarn: number
  agentCpuCrit: number
  agentMemoryWarn: number
  agentMemoryCrit: number
  agentDiskWarn: number
  agentDiskCrit: number
  /** Minutes CPU and memory must stay over a level before it counts. */
  agentForMinutes: number
  /** Confirmation retries before a failure is recorded (0-5). */
  retries: number
  /** Seconds between retries. */
  retryInterval: number
  /** Flap detection: inherit the server default, or force it on/off. */
  flapMode: FlapMode
  /** Status changes that start flapping; 0 = default. */
  flapThreshold: number
  /** Flap window in minutes; 0 = default. */
  flapWindowMinutes: number
}

export type FlapMode = 'inherit' | 'enabled' | 'disabled'

export const MAX_SOUL_RETRIES = 5
export const DEFAULT_RETRY_INTERVAL_SECONDS = 5

export const defaultSoulFormData: SoulFormData = {
  name: '',
  type: 'http',
  target: '',
  enabled: true,
  weight: 60,
  timeout: 10,
  tags: [],
  httpMethod: 'GET',
  httpValidStatus: '200',
  httpFollowRedirects: true,
  httpHeaders: [],
  httpBodyContains: '',
  tcpSend: '',
  tcpExpectRegex: '',
  tcpProtocol: '',
  udpSendHex: '',
  udpExpectContains: '',
  dnsRecordType: 'A',
  dnsExpected: '',
  icmpCount: 4,
  icmpInterval: 1,
  icmpMaxLossPercent: 100,
  smtpStartTLS: true,
  smtpBannerContains: '',
  imapTLS: true,
  imapMailbox: '',
  imapUsername: '',
  imapPassword: '',
  grpcService: '',
  grpcTLS: false,
  websocketPingCheck: true,
  websocketSend: '',
  websocketExpectContains: '',
  tlsExpiryWarnDays: 30,
  tlsExpiryCriticalDays: 7,
  heartbeatGrace: 0,
  agentEnabled: false,
  agentCpuWarn: 85,
  agentCpuCrit: 98,
  agentMemoryWarn: 90,
  agentMemoryCrit: 97,
  agentDiskWarn: 85,
  agentDiskCrit: 95,
  agentForMinutes: 5,
  retries: 0,
  retryInterval: DEFAULT_RETRY_INTERVAL_SECONDS,
  flapMode: 'inherit',
  flapThreshold: 0,
  flapWindowMinutes: 0,
}

export const soulTypeOptions: Array<{ value: SoulType; label: string }> = [
  { value: 'http', label: 'HTTP' },
  { value: 'tcp', label: 'TCP' },
  { value: 'udp', label: 'UDP' },
  { value: 'dns', label: 'DNS' },
  { value: 'icmp', label: 'ICMP' },
  { value: 'smtp', label: 'SMTP' },
  { value: 'imap', label: 'IMAP' },
  { value: 'grpc', label: 'gRPC' },
  { value: 'websocket', label: 'WebSocket' },
  { value: 'tls', label: 'TLS' },
  { value: 'heartbeat', label: 'Heartbeat (push / cron)' },
]

/** Push monitors have no target: the monitored job calls AnubisWatch. */
export const soulTypeHasTarget = (type: SoulType) => type !== 'heartbeat'

export const soulTargetHints: Record<SoulType, { label: string; placeholder: string; help: string }> = {
  http: {
    label: 'HTTP URL',
    placeholder: 'https://api.example.com/health',
    help: 'Address to request. https:// is added if you leave it out.',
  },
  tcp: {
    label: 'TCP Host and Port',
    placeholder: 'api.example.com:443',
    help: 'Host:port pair for a TCP connect check.',
  },
  udp: {
    label: 'UDP Host and Port',
    placeholder: 'dns.example.com:53',
    help: 'Host:port pair for a UDP probe.',
  },
  dns: {
    label: 'DNS Name',
    placeholder: 'example.com',
    help: 'Domain name to resolve.',
  },
  icmp: {
    label: 'ICMP Host or IP',
    placeholder: '1.1.1.1',
    help: 'Hostname or IP address to ping.',
  },
  smtp: {
    label: 'SMTP Host and Port',
    placeholder: 'mail.example.com:587',
    help: 'Mail server host:port for SMTP connectivity.',
  },
  imap: {
    label: 'IMAP Host and Port',
    placeholder: 'mail.example.com:993',
    help: 'Mail server host:port; 993 for implicit TLS, 143 for plain IMAP.',
  },
  grpc: {
    label: 'gRPC Host and Port',
    placeholder: 'grpc.example.com:443',
    help: 'gRPC endpoint host:port.',
  },
  websocket: {
    label: 'WebSocket URL',
    placeholder: 'wss://stream.example.com/health',
    help: 'WebSocket URL, usually ws:// or wss://.',
  },
  tls: {
    label: 'TLS Host and Port',
    placeholder: 'api.example.com:443',
    help: 'Host:port pair whose certificate should be checked.',
  },
  heartbeat: {
    label: 'No target',
    placeholder: '',
    help: 'The job pings a secret URL shown after the soul is created.',
  },
}

const parseNumber = (value: number, fallback: number) => Number.isFinite(value) ? value : fallback

const parseIntervalSeconds = (value = '', fallback = 1) => {
  const legacy = Number(value)
  if (Number.isFinite(legacy) && legacy > 0) return legacy

  const units: Record<string, number> = { ns: 1e-9, us: 1e-6, 'µs': 1e-6, 'μs': 1e-6, ms: 1e-3, s: 1, m: 60, h: 3600 }
  let consumed = ''
  let seconds = 0
  for (const match of value.matchAll(/(\d+(?:\.\d*)?|\.\d+)(ns|us|µs|μs|ms|s|m|h)/g)) {
    consumed += match[0]
    seconds += Number(match[1]) * units[match[2]]
  }
  return consumed === value && Number.isFinite(seconds) && seconds > 0 ? seconds : fallback
}

// Go durations accept nanoseconds but not scientific notation.
const durationSeconds = (seconds: number) =>
  seconds > 0 && seconds < 1e-6 ? `${Math.round(seconds * 1e9)}ns` : `${seconds}s`

const parseNumberList = (value: string, fallback: number[]) => {
  const parsed = value
    .split(/[,\s]+/)
    .map((part) => Number(part.trim()))
    .filter((part) => Number.isInteger(part) && part > 0)
  return parsed.length > 0 ? parsed : fallback
}

const parseDnsAnswers = (value: string, type: string) =>
  value
    // SRV records can contain a parenthesized priority, weight pair.
    .split(type === 'SRV' ? /\n|,(?![^()\n]*\))/ : /[,\n]+/)
    .map((part) => part.trim())
    .filter(Boolean)

export const nextSoulFormDataForType = (current: SoulFormData, type: SoulType): SoulFormData => ({
  ...defaultSoulFormData,
  name: current.name,
  type,
  enabled: current.enabled,
  weight: current.weight,
  timeout: current.timeout,
  tags: current.tags,
  retries: current.retries,
  retryInterval: current.retryInterval,
  flapMode: current.flapMode,
  flapThreshold: current.flapThreshold,
  flapWindowMinutes: current.flapWindowMinutes,
})

/** The host agent fields of a soul; a soul without one keeps the defaults. */
function agentFormFields(soul: Soul): Pick<SoulFormData,
  'agentEnabled' | 'agentCpuWarn' | 'agentCpuCrit' | 'agentMemoryWarn' | 'agentMemoryCrit' | 'agentDiskWarn' | 'agentDiskCrit' | 'agentForMinutes'> {
  const agent = soul.agent
  if (!agent) {
    const d = defaultSoulFormData
    return {
      agentEnabled: false, agentCpuWarn: d.agentCpuWarn, agentCpuCrit: d.agentCpuCrit,
      agentMemoryWarn: d.agentMemoryWarn, agentMemoryCrit: d.agentMemoryCrit,
      agentDiskWarn: d.agentDiskWarn, agentDiskCrit: d.agentDiskCrit, agentForMinutes: d.agentForMinutes,
    }
  }
  const sustained = agent.cpu_percent?.for ?? agent.memory_percent?.for
  return {
    agentEnabled: true,
    agentCpuWarn: agent.cpu_percent?.warn ?? 0,
    agentCpuCrit: agent.cpu_percent?.crit ?? 0,
    agentMemoryWarn: agent.memory_percent?.warn ?? 0,
    agentMemoryCrit: agent.memory_percent?.crit ?? 0,
    agentDiskWarn: agent.disk_percent?.warn ?? 0,
    agentDiskCrit: agent.disk_percent?.crit ?? 0,
    agentForMinutes: parseIntervalSeconds(sustained, 0) / 60,
  }
}

export function soulFormDataFromSoul(soul: Soul): SoulFormData {
  const http = soul.http ?? soul.http_config
  const tcp = soul.tcp ?? soul.tcp_config
  const dns = soul.dns ?? soul.dns_config

  return {
    ...defaultSoulFormData,
    name: soul.name || '',
    type: soul.type || 'http',
    target: soul.target || '',
    enabled: soul.enabled ?? true,
    weight: typeof soul.weight === 'number' && soul.weight > 0 ? soul.weight : 60,
    timeout: typeof soul.timeout === 'number' && soul.timeout > 0 ? soul.timeout : 10,
    tags: soul.tags || [],
    httpMethod: http?.method || 'GET',
    httpValidStatus: http?.valid_status?.join(', ') || '200',
    // The server leaves it off when omitted; show what a stored monitor does.
    httpFollowRedirects: http ? (http.follow_redirects ?? false) : soul.type !== 'http',
    httpHeaders: Object.entries(http?.headers ?? {}).map(([name, value]) => ({ name, value: String(value) })),
    httpBodyContains: http?.body_contains || '',
    tcpSend: tcp?.send || '',
    tcpExpectRegex: tcp?.expect_regex || '',
    tcpProtocol: tcp?.protocol === 'postgres' || tcp?.protocol === 'mysql' ? tcp.protocol : '',
    udpSendHex: soul.udp?.send_hex || '',
    udpExpectContains: soul.udp?.expect_contains || '',
    dnsRecordType: dns?.record_type || 'A',
    dnsExpected: dns?.expected?.join(', ') || '',
    icmpCount: soul.icmp?.count ?? 4,
    icmpInterval: parseIntervalSeconds(soul.icmp?.interval),
    icmpMaxLossPercent: soul.icmp?.max_loss_percent ?? 100,
    smtpStartTLS: soul.smtp?.starttls ?? true,
    smtpBannerContains: soul.smtp?.banner_contains || '',
    imapTLS: soul.imap?.tls ?? true,
    imapMailbox: soul.imap?.check_mailbox || '',
    imapUsername: soul.imap?.auth?.username || '',
    imapPassword: soul.imap?.auth?.password || '',
    grpcService: soul.grpc?.service || '',
    grpcTLS: soul.grpc?.tls ?? false,
    websocketPingCheck: soul.websocket?.ping_check ?? true,
    websocketSend: soul.websocket?.send || '',
    websocketExpectContains: soul.websocket?.expect_contains || '',
    tlsExpiryWarnDays: soul.tls?.expiry_warn_days ?? 30,
    tlsExpiryCriticalDays: soul.tls?.expiry_critical_days ?? 7,
    heartbeatGrace: parseIntervalSeconds(soul.heartbeat?.grace, 0),
    ...agentFormFields(soul),
    retries: soul.retries ?? 0,
    retryInterval: parseIntervalSeconds(soul.retry_interval, DEFAULT_RETRY_INTERVAL_SECONDS),
    flapMode: soul.flap_detection ? (soul.flap_detection.enabled ? 'enabled' : 'disabled') : 'inherit',
    flapThreshold: soul.flap_detection?.threshold ?? 0,
    flapWindowMinutes: parseIntervalSeconds(soul.flap_detection?.window, 0) / 60,
  }
}

/** A 3xx code can never be the final answer while redirects are followed. */
export function expectsUnreachableRedirect(formData: SoulFormData): boolean {
  return formData.httpFollowRedirects && /\b30[12378]\b/.test(formData.httpValidStatus)
}

/** Adds https:// to a website typed without a scheme, as a browser does. */
export function completeTarget(type: SoulType, target: string): string {
  const trimmed = target.trim()
  return type === 'http' && trimmed && !/^[a-z][a-z\d+.-]*:\/\//i.test(trimmed) ? `https://${trimmed}` : trimmed
}

export function buildSoulPayload(
  formData: SoulFormData,
  workspaceID = 'default'
): Omit<Soul, 'id' | 'created_at' | 'updated_at'> {
  const payload: Omit<Soul, 'id' | 'created_at' | 'updated_at'> = {
    name: formData.name,
    type: formData.type,
    target: completeTarget(formData.type, formData.target),
    enabled: formData.enabled,
    weight: parseNumber(formData.weight, 60),
    timeout: parseNumber(formData.timeout, 10),
    tags: formData.tags,
    workspace_id: workspaceID,
    ...buildReliabilityFields(formData),
  }

  switch (formData.type) {
    case 'http':
      payload.http = {
        method: formData.httpMethod as HttpMethod,
        valid_status: parseNumberList(formData.httpValidStatus, [200]),
        follow_redirects: formData.httpFollowRedirects,
        headers: Object.fromEntries(formData.httpHeaders.filter((h) => h.name.trim()).map((h) => [h.name.trim(), h.value])),
        // Always present, so that clearing it overrides the stored text.
        body_contains: formData.httpBodyContains || undefined,
      }
      break
    case 'tcp':
      // A database handshake replaces send/expect and the server rejects both
      // together. All keys are always present (undefined clears) so that
      // mergeSoulEdit cannot layer a stored send/expect over a newly chosen
      // handshake, or a stored handshake over new send/expect.
      payload.tcp = {
        protocol: formData.tcpProtocol || undefined,
        send: formData.tcpProtocol ? undefined : formData.tcpSend || undefined,
        expect_regex: formData.tcpProtocol ? undefined : formData.tcpExpectRegex || undefined,
        // banner_match has no form field: clear a stored one only when a
        // handshake is chosen, otherwise leave it alone.
        ...(formData.tcpProtocol ? { banner_match: undefined } : {}),
      }
      break
    case 'udp':
      payload.udp = {
        send_hex: formData.udpSendHex || undefined,
        expect_contains: formData.udpExpectContains || undefined,
      }
      break
    case 'dns':
      payload.dns = {
        record_type: formData.dnsRecordType as DnsRecordType,
        expected: parseDnsAnswers(formData.dnsExpected, formData.dnsRecordType),
      }
      break
    case 'icmp':
      payload.icmp = {
        count: parseNumber(formData.icmpCount, 4),
        interval: durationSeconds(parseNumber(formData.icmpInterval, 1)),
        max_loss_percent: parseNumber(formData.icmpMaxLossPercent, 100),
      }
      break
    case 'smtp':
      payload.smtp = {
        starttls: formData.smtpStartTLS,
        banner_contains: formData.smtpBannerContains || undefined,
      }
      break
    case 'imap':
      payload.imap = {
        tls: formData.imapTLS,
        check_mailbox: formData.imapMailbox || undefined,
        auth: formData.imapUsername ? { username: formData.imapUsername, password: formData.imapPassword } : undefined,
      }
      break
    case 'grpc':
      payload.grpc = {
        service: formData.grpcService || undefined,
        tls: formData.grpcTLS,
        metadata: {},
      }
      break
    case 'websocket':
      payload.websocket = {
        headers: {},
        ping_check: formData.websocketPingCheck,
        send: formData.websocketSend || undefined,
        expect_contains: formData.websocketExpectContains || undefined,
      }
      break
    case 'tls':
      payload.tls = {
        expiry_warn_days: parseNumber(formData.tlsExpiryWarnDays, 30),
        expiry_critical_days: parseNumber(formData.tlsExpiryCriticalDays, 7),
      }
      break
    case 'heartbeat': {
      // No target; the ping token is generated and kept by the server.
      payload.target = ''
      const grace = parseNumber(formData.heartbeatGrace, 0)
      payload.heartbeat = grace > 0 ? { grace: `${grace}s` } : {}
      if (formData.agentEnabled) payload.agent = buildAgentConfig(formData)
      break
    }
  }

  return payload
}

/**
 * Thresholds of a host agent soul. CPU and memory share one sustained
 * duration (a short spike must not page); disk has none, it only grows. Every
 * metric is always sent, zeros included, so an edit that clears a level
 * overrides the stored one.
 */
function buildAgentConfig(formData: SoulFormData): NonNullable<Soul['agent']> {
  const level = (v: number) => Math.min(Math.max(parseNumber(v, 0), 0), 100)
  const sustained = durationSeconds(Math.max(parseNumber(formData.agentForMinutes, 0), 0) * 60)
  return {
    cpu_percent: { warn: level(formData.agentCpuWarn), crit: level(formData.agentCpuCrit), for: sustained },
    memory_percent: { warn: level(formData.agentMemoryWarn), crit: level(formData.agentMemoryCrit), for: sustained },
    disk_percent: { warn: level(formData.agentDiskWarn), crit: level(formData.agentDiskCrit) },
  }
}

/**
 * Retry and flap-detection fields. Every key is always present so an edit
 * that clears a setting overrides the stored value (undefined is dropped
 * from the JSON body, which restores the server default).
 */
function buildReliabilityFields(formData: SoulFormData): Pick<Soul, 'retries' | 'retry_interval' | 'flap_detection'> {
  const retries = Math.min(Math.max(Math.trunc(parseNumber(formData.retries, 0)), 0), MAX_SOUL_RETRIES)
  const retryInterval = parseNumber(formData.retryInterval, DEFAULT_RETRY_INTERVAL_SECONDS)
  let flap: Soul['flap_detection']
  if (formData.flapMode !== 'inherit') {
    flap = { enabled: formData.flapMode === 'enabled' }
    const threshold = Math.trunc(parseNumber(formData.flapThreshold, 0))
    if (threshold > 0) flap.threshold = threshold
    const windowMinutes = parseNumber(formData.flapWindowMinutes, 0)
    if (windowMinutes > 0) flap.window = `${windowMinutes}m`
  }
  return {
    retries: retries > 0 ? retries : undefined,
    retry_interval: retries > 0 && retryInterval > 0 ? `${retryInterval}s` : undefined,
    flap_detection: flap,
  }
}

const protocolKeys = ['http', 'tcp', 'udp', 'dns', 'icmp', 'smtp', 'imap', 'grpc', 'websocket', 'tls', 'heartbeat'] as const
const legacyProtocolKeys = ['http_config', 'tcp_config', 'dns_config'] as const
// Fields the server computes or owns; sending them back is pointless.
const serverManagedSoulKeys = ['id', 'created_at', 'updated_at', 'status', 'last_check', 'latency', 'flapping'] as const
// Maps the edit form never shows (HTTP headers it does); an empty map from the form means
// "unchanged", not "delete every header".
const preservedMapKeys = ['headers', 'metadata'] as const

type SoulRecord = Record<string, unknown>

function isRecord(value: unknown): value is SoulRecord {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

/**
 * Layers an edit-form payload over the soul being edited.
 *
 * PUT /souls/:id replaces the whole record and the form only covers a
 * subset of fields, so saving used to drop everything else (body_regex,
 * json_path, DNS nameservers, TLS expected_issuer, auth, …). Redacted
 * secrets come back as their placeholder, which the server maps to the stored
 * value. When the type changes, the old protocol block is dropped.
 */
export function mergeSoulEdit(
  original: Soul,
  payload: ReturnType<typeof buildSoulPayload>
): ReturnType<typeof buildSoulPayload> {
  const base: SoulRecord = { ...(original as unknown as SoulRecord) }
  for (const key of serverManagedSoulKeys) delete base[key]
  // The form owns the agent block: switching it off must not bring the
  // stored one back. Fields it does not edit (a per-metric "for" set through
  // the API) are layered back below.
  delete base.agent
  const legacy: SoulRecord = {
    http: base.http ?? base.http_config,
    tcp: base.tcp ?? base.tcp_config,
    dns: base.dns ?? base.dns_config,
  }
  for (const key of legacyProtocolKeys) delete base[key]
  for (const key of protocolKeys) {
    if (key !== payload.type) delete base[key]
  }

  const merged: SoulRecord = { ...base, ...(payload as unknown as SoulRecord) }
  const agentBefore = (original as unknown as SoulRecord).agent
  if (isRecord(merged.agent) && isRecord(agentBefore)) {
    const agent: SoulRecord = { ...merged.agent }
    for (const metric of Object.keys(agent)) {
      const before = agentBefore[metric]
      const now = agent[metric]
      if (isRecord(before) && isRecord(now)) {
        const updated = { ...before, ...now }
        // The shared field only replaces distinct API durations when edited.
        if (metric === 'memory_percent' && typeof now.for === 'string' &&
            parseIntervalSeconds(now.for, 0) / 60 === agentFormFields(original).agentForMinutes) {
          updated.for = before.for
        }
        agent[metric] = updated
      }
    }
    merged.agent = agent
  }
  const key = payload.type
  const previous = original.type === payload.type ? (legacy[key] ?? base[key]) : undefined
  const next = (payload as unknown as SoulRecord)[key]
  if (isRecord(previous) && isRecord(next)) {
    const block: SoulRecord = { ...previous, ...next }
    if (key === 'heartbeat' && !('grace' in next)) delete block.grace
    for (const mapKey of preservedMapKeys) {
      if (key === 'http') break
      const incoming = next[mapKey]
      if (isRecord(incoming) && Object.keys(incoming).length === 0 && isRecord(previous[mapKey])) {
        block[mapKey] = previous[mapKey]
      }
    }
    // A TXT value may contain commas, which the form's list cannot show apart.
    // Untouched text means the stored values.
    const stored = previous.expected
    if (key === 'dns' && Array.isArray(stored) && parseDnsAnswers(stored.join(', '), payload.dns?.record_type ?? '').join() === parseDnsAnswers(payload.dns?.expected?.join(', ') ?? '', payload.dns?.record_type ?? '').join()) {
      block.expected = stored
    }
    merged[key] = block
  }
  return merged as unknown as ReturnType<typeof buildSoulPayload>
}
