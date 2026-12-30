import { Fragment } from 'react'
import { X } from 'lucide-react'
import { expectsUnreachableRedirect, soulTypeOptions, type SoulFormData } from '../utils/soulForm'

interface SoulProtocolFieldsProps {
  formData: SoulFormData
  setFormData: (data: SoulFormData) => void
}

const fieldClass = 'w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white placeholder:text-gray-600 focus:outline-none focus:border-amber-500/50'

export function SoulProtocolFields({ formData, setFormData }: SoulProtocolFieldsProps) {
  const setHeader = (index: number, change: { name?: string; value?: string }) =>
    setFormData({ ...formData, httpHeaders: formData.httpHeaders.map((h, i) => i === index ? { ...h, ...change } : h) })
  const typeLabel = soulTypeOptions.find((option) => option.value === formData.type)?.label || formData.type.toUpperCase()

  return (
    <div className="rounded-xl border border-gray-700/60 bg-gray-950/50 p-4 space-y-4">
      <h3 className="text-sm font-semibold text-white">{typeLabel} Settings</h3>

      {formData.type === 'http' && (
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
          <div>
            <label htmlFor="http-method" className="block text-sm font-medium text-gray-300 mb-2">HTTP Method</label>
            <select
              id="http-method"
              value={formData.httpMethod}
              onChange={(e) => setFormData({ ...formData, httpMethod: e.target.value })}
              className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white focus:outline-none focus:border-amber-500/50"
            >
              {['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD', 'OPTIONS'].map((method) => (
                <option key={method} value={method}>{method}</option>
              ))}
            </select>
          </div>
          <div>
            <label htmlFor="http-valid-status" className="block text-sm font-medium text-gray-300 mb-2">Valid Status Codes</label>
            <input
              id="http-valid-status"
              type="text"
              value={formData.httpValidStatus}
              onChange={(e) => setFormData({ ...formData, httpValidStatus: e.target.value })}
              placeholder="200, 204"
              pattern="\s*(\d{3}([,\s]+\d{3})*[,\s]*)?"
              title="Three-digit codes separated by commas, such as 200, 204. Ranges are not supported."
              className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white placeholder:text-gray-600 focus:outline-none focus:border-amber-500/50"
            />
          </div>
          <div className="sm:col-span-2">
            <label className="flex items-center gap-3 text-sm text-gray-300">
              <input
                type="checkbox"
                checked={formData.httpFollowRedirects}
                onChange={(e) => setFormData({ ...formData, httpFollowRedirects: e.target.checked })}
                aria-describedby="http-follow-redirects-hint"
                className="w-4 h-4 rounded border-gray-600 text-amber-500 focus:ring-amber-500/20"
              />
              Follow redirects
            </label>
            <p id="http-follow-redirects-hint" className="mt-1 text-xs text-gray-400">
              {formData.httpFollowRedirects
                ? 'If the address redirects (301, 302…), the page it leads to is checked.'
                : 'Only the first answer is checked, so a redirect counts as down unless its code is listed above.'}
            </p>
            {expectsUnreachableRedirect(formData) && (
              <p role="alert" className="mt-1 text-xs text-amber-400">
                A redirect code is listed above. Turn off “Follow redirects” to check for the redirect itself.
              </p>
            )}
          </div>
          <div className="sm:col-span-2">
            <label htmlFor="http-body-contains" className="block text-sm font-medium text-gray-300 mb-2">Page must contain</label>
            <input
              id="http-body-contains"
              type="text"
              value={formData.httpBodyContains}
              onChange={(e) => setFormData({ ...formData, httpBodyContains: e.target.value })}
              placeholder="Optional text, such as Welcome"
              className={fieldClass}
            />
          </div>
          <div className="sm:col-span-2 space-y-2">
            <div className="flex items-center justify-between">
              <span className="text-sm font-medium text-gray-300">Request headers</span>
              <button type="button" onClick={() => setFormData({ ...formData, httpHeaders: [...formData.httpHeaders, { name: '', value: '' }] })} className="text-sm text-amber-400 hover:text-amber-300">
                Add header
              </button>
            </div>
            {formData.httpHeaders.map((header, i) => (
              <div key={i} className="flex items-center gap-2">
                <input
                  type="text"
                  aria-label={`Header ${i + 1} name`}
                  value={header.name}
                  required={header.value !== ''}
                  onChange={(e) => setHeader(i, { name: e.target.value })}
                  placeholder="Authorization"
                  className={`min-w-0 ${fieldClass}`}
                />
                <input
                  type="text"
                  aria-label={`Header ${i + 1} value`}
                  value={header.value}
                  onChange={(e) => setHeader(i, { value: e.target.value })}
                  placeholder="Bearer …"
                  className={`min-w-0 ${fieldClass}`}
                />
                <button
                  type="button"
                  aria-label={`Remove header ${i + 1}`}
                  onClick={() => setFormData({ ...formData, httpHeaders: formData.httpHeaders.filter((_, at) => at !== i) })}
                  className="p-2 shrink-0 text-gray-500 hover:text-rose-400"
                >
                  <X className="w-4 h-4" />
                </button>
              </div>
            ))}
            {formData.httpHeaders.some((header) => header.value === '[REDACTED]') && (
              <p className="text-xs text-gray-500">[REDACTED] stands for a stored value and keeps it. Type it again after changing the address or method.</p>
            )}
          </div>
        </div>
      )}

      {formData.type === 'tcp' && (
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
          <div className="sm:col-span-2">
            <label htmlFor="tcp-protocol" className="block text-sm font-medium text-gray-300 mb-2">Handshake</label>
            <select
              id="tcp-protocol"
              value={formData.tcpProtocol}
              onChange={(e) => setFormData({ ...formData, tcpProtocol: e.target.value as typeof formData.tcpProtocol })}
              className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white focus:outline-none focus:border-amber-500/50"
            >
              <option value="">None (plain connect, or send/expect below)</option>
              <option value="postgres">PostgreSQL (no credentials needed)</option>
              <option value="mysql">MySQL (no credentials needed)</option>
            </select>
          </div>
          <div>
            <label htmlFor="tcp-send" className="block text-sm font-medium text-gray-300 mb-2">Send Text</label>
            <input
              id="tcp-send"
              type="text"
              value={formData.tcpSend}
              disabled={formData.tcpProtocol !== ''}
              onChange={(e) => setFormData({ ...formData, tcpSend: e.target.value })}
              placeholder="Optional payload"
              className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white placeholder:text-gray-600 focus:outline-none focus:border-amber-500/50"
            />
          </div>
          <div>
            <label htmlFor="tcp-expect" className="block text-sm font-medium text-gray-300 mb-2">Expected Banner Regex</label>
            <input
              id="tcp-expect"
              type="text"
              value={formData.tcpExpectRegex}
              disabled={formData.tcpProtocol !== ''}
              onChange={(e) => setFormData({ ...formData, tcpExpectRegex: e.target.value })}
              placeholder="^220"
              className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white placeholder:text-gray-600 focus:outline-none focus:border-amber-500/50"
            />
          </div>
        </div>
      )}

      {formData.type === 'udp' && (
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
          <div>
            <label htmlFor="udp-send-hex" className="block text-sm font-medium text-gray-300 mb-2">UDP Send Hex</label>
            <input
              id="udp-send-hex"
              type="text"
              value={formData.udpSendHex}
              onChange={(e) => setFormData({ ...formData, udpSendHex: e.target.value })}
              placeholder="Optional hex payload"
              className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white placeholder:text-gray-600 focus:outline-none focus:border-amber-500/50"
            />
          </div>
          <div>
            <label htmlFor="udp-expect" className="block text-sm font-medium text-gray-300 mb-2">Expected Response Text</label>
            <input
              id="udp-expect"
              type="text"
              value={formData.udpExpectContains}
              onChange={(e) => setFormData({ ...formData, udpExpectContains: e.target.value })}
              placeholder="Optional response fragment"
              className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white placeholder:text-gray-600 focus:outline-none focus:border-amber-500/50"
            />
          </div>
        </div>
      )}

      {formData.type === 'dns' && (
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
          <div>
            <label htmlFor="dns-record-type" className="block text-sm font-medium text-gray-300 mb-2">DNS Record Type</label>
            <select
              id="dns-record-type"
              value={formData.dnsRecordType}
              onChange={(e) => setFormData({ ...formData, dnsRecordType: e.target.value })}
              className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white focus:outline-none focus:border-amber-500/50"
            >
              {['A', 'AAAA', 'CNAME', 'MX', 'TXT', 'NS', 'SOA', 'PTR', 'SRV'].map((recordType) => (
                <option key={recordType} value={recordType}>{recordType}</option>
              ))}
            </select>
          </div>
          <div>
            <label htmlFor="dns-expected" className="block text-sm font-medium text-gray-300 mb-2">Expected DNS Values</label>
            <input
              id="dns-expected"
              type="text"
              value={formData.dnsExpected}
              onChange={(e) => setFormData({ ...formData, dnsExpected: e.target.value })}
              placeholder="Optional, comma separated"
              className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white placeholder:text-gray-600 focus:outline-none focus:border-amber-500/50"
            />
          </div>
        </div>
      )}

      {formData.type === 'icmp' && (
        <div className="grid grid-cols-1 sm:grid-cols-3 gap-4">
          <div>
            <label htmlFor="icmp-count" className="block text-sm font-medium text-gray-300 mb-2">ICMP Count</label>
            <input
              id="icmp-count"
              type="number"
              min="1"
              value={formData.icmpCount}
              onChange={(e) => setFormData({ ...formData, icmpCount: parseInt(e.target.value) })}
              className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white focus:outline-none focus:border-amber-500/50"
            />
          </div>
          <div>
            <label htmlFor="icmp-interval" className="block text-sm font-medium text-gray-300 mb-2">Interval Seconds</label>
            <input
              id="icmp-interval"
              type="number"
              min="0"
              step="any"
              value={formData.icmpInterval}
              onChange={(e) => setFormData({ ...formData, icmpInterval: parseFloat(e.target.value) })}
              className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white focus:outline-none focus:border-amber-500/50"
            />
          </div>
          <div>
            <label htmlFor="icmp-loss" className="block text-sm font-medium text-gray-300 mb-2">Max Loss Percent</label>
            <input
              id="icmp-loss"
              type="number"
              min="0"
              max="100"
              value={formData.icmpMaxLossPercent}
              onChange={(e) => setFormData({ ...formData, icmpMaxLossPercent: parseInt(e.target.value) })}
              className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white focus:outline-none focus:border-amber-500/50"
            />
          </div>
        </div>
      )}

      {formData.type === 'smtp' && (
        <div className="space-y-4">
          <label className="flex items-center gap-3 text-sm text-gray-300">
            <input
              type="checkbox"
              checked={formData.smtpStartTLS}
              onChange={(e) => setFormData({ ...formData, smtpStartTLS: e.target.checked })}
              className="w-4 h-4 rounded border-gray-600 text-amber-500 focus:ring-amber-500/20"
            />
            Require STARTTLS
          </label>
          <div>
            <label htmlFor="smtp-banner" className="block text-sm font-medium text-gray-300 mb-2">Expected SMTP Banner</label>
            <input
              id="smtp-banner"
              type="text"
              value={formData.smtpBannerContains}
              onChange={(e) => setFormData({ ...formData, smtpBannerContains: e.target.value })}
              placeholder="Optional banner fragment"
              className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white placeholder:text-gray-600 focus:outline-none focus:border-amber-500/50"
            />
          </div>
        </div>
      )}

      {formData.type === 'imap' && (
        <div className="space-y-4">
          <label className="flex items-center gap-3 text-sm text-gray-300">
            <input
              type="checkbox"
              checked={formData.imapTLS}
              onChange={(e) => setFormData({ ...formData, imapTLS: e.target.checked })}
              className="w-4 h-4 rounded border-gray-600 text-amber-500 focus:ring-amber-500/20"
            />
            Use TLS
          </label>
          <div className="grid grid-cols-2 gap-4">
            <div>
              <label htmlFor="imap-username" className="block text-sm font-medium text-gray-300 mb-2">Username</label>
              <input
                id="imap-username"
                type="text"
                autoComplete="off"
                value={formData.imapUsername}
                onChange={(e) => setFormData({ ...formData, imapUsername: e.target.value })}
                placeholder="Optional; enables login check"
                className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white placeholder:text-gray-600 focus:outline-none focus:border-amber-500/50"
              />
            </div>
            <div>
              <label htmlFor="imap-password" className="block text-sm font-medium text-gray-300 mb-2">Password</label>
              <input
                id="imap-password"
                type="password"
                autoComplete="new-password"
                value={formData.imapPassword}
                onChange={(e) => setFormData({ ...formData, imapPassword: e.target.value })}
                className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white placeholder:text-gray-600 focus:outline-none focus:border-amber-500/50"
              />
            </div>
          </div>
          <div>
            <label htmlFor="imap-mailbox" className="block text-sm font-medium text-gray-300 mb-2">Mailbox to Select</label>
            <input
              id="imap-mailbox"
              type="text"
              value={formData.imapMailbox}
              onChange={(e) => setFormData({ ...formData, imapMailbox: e.target.value })}
              placeholder="Optional, e.g. INBOX (requires login)"
              className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white placeholder:text-gray-600 focus:outline-none focus:border-amber-500/50"
            />
          </div>
        </div>
      )}

      {formData.type === 'grpc' && (
        <div>
          <label htmlFor="grpc-service" className="block text-sm font-medium text-gray-300 mb-2">gRPC Service Name</label>
          <input
            id="grpc-service"
            type="text"
            value={formData.grpcService}
            onChange={(e) => setFormData({ ...formData, grpcService: e.target.value })}
            placeholder="Optional health service"
            className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white placeholder:text-gray-600 focus:outline-none focus:border-amber-500/50"
          />
          <label className="mt-4 flex items-center gap-3 text-sm text-gray-300">
            <input
              type="checkbox"
              checked={formData.grpcTLS}
              onChange={(e) => setFormData({ ...formData, grpcTLS: e.target.checked })}
              aria-describedby="grpc-tls-hint"
              className="w-4 h-4 rounded border-gray-600 text-amber-500 focus:ring-amber-500/20"
            />
            Connect with TLS
          </label>
          <p id="grpc-tls-hint" className="mt-1 text-xs text-gray-400">
            {formData.grpcTLS
              ? 'The connection is encrypted and the certificate is checked.'
              : 'The connection is not encrypted. A server that expects TLS, usual on port 443, then counts as down.'}
          </p>
        </div>
      )}

      {formData.type === 'websocket' && (
        <div className="space-y-4">
          <label className="flex items-center gap-3 text-sm text-gray-300">
            <input
              type="checkbox"
              checked={formData.websocketPingCheck}
              onChange={(e) => setFormData({ ...formData, websocketPingCheck: e.target.checked })}
              className="w-4 h-4 rounded border-gray-600 text-amber-500 focus:ring-amber-500/20"
            />
            Send WebSocket ping
          </label>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
            <div>
              <label htmlFor="websocket-send" className="block text-sm font-medium text-gray-300 mb-2">Send Message</label>
              <input
                id="websocket-send"
                type="text"
                value={formData.websocketSend}
                onChange={(e) => setFormData({ ...formData, websocketSend: e.target.value })}
                placeholder="Optional message"
                className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white placeholder:text-gray-600 focus:outline-none focus:border-amber-500/50"
              />
            </div>
            <div>
              <label htmlFor="websocket-expect" className="block text-sm font-medium text-gray-300 mb-2">Expected Message Text</label>
              <input
                id="websocket-expect"
                type="text"
                value={formData.websocketExpectContains}
                onChange={(e) => setFormData({ ...formData, websocketExpectContains: e.target.value })}
                placeholder="Optional response fragment"
                className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white placeholder:text-gray-600 focus:outline-none focus:border-amber-500/50"
              />
            </div>
          </div>
        </div>
      )}

      {formData.type === 'tls' && (
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
          <div>
            <label htmlFor="tls-warn" className="block text-sm font-medium text-gray-300 mb-2">Expiry Warning Days</label>
            <input
              id="tls-warn"
              type="number"
              min="1"
              value={formData.tlsExpiryWarnDays}
              onChange={(e) => setFormData({ ...formData, tlsExpiryWarnDays: parseInt(e.target.value) })}
              className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white focus:outline-none focus:border-amber-500/50"
            />
          </div>
          <div>
            <label htmlFor="tls-critical" className="block text-sm font-medium text-gray-300 mb-2">Expiry Critical Days</label>
            <input
              id="tls-critical"
              type="number"
              min="1"
              value={formData.tlsExpiryCriticalDays}
              onChange={(e) => setFormData({ ...formData, tlsExpiryCriticalDays: parseInt(e.target.value) })}
              className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white focus:outline-none focus:border-amber-500/50"
            />
          </div>
        </div>
      )}

      {formData.type === 'heartbeat' && (
        <div className="space-y-2">
          <label htmlFor="heartbeat-grace" className="block text-sm font-medium text-gray-300 mb-2">Grace Period (seconds)</label>
          <input
            id="heartbeat-grace"
            type="number"
            min="0"
            step="any"
            value={formData.heartbeatGrace}
            onChange={(e) => setFormData({ ...formData, heartbeatGrace: Number(e.target.value) || 0 })}
            className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white focus:outline-none focus:border-amber-500/50"
          />
          <p className="text-xs text-gray-500">
            How late a ping may be before the soul is judged dead. 0 uses half the interval.
            The interval below is how often the job is expected to ping.
          </p>

          <div className="flex items-center gap-3 p-4 bg-gray-800/50 rounded-xl mt-4">
            <input
              type="checkbox"
              id="agent-enabled"
              checked={formData.agentEnabled}
              onChange={(e) => setFormData({ ...formData, agentEnabled: e.target.checked })}
              className="w-5 h-5 rounded border-gray-600 text-amber-500 focus:ring-amber-500/20"
            />
            <label htmlFor="agent-enabled" className="text-sm text-gray-300">
              Watch this server's CPU, memory and disk (host agent)
            </label>
          </div>

          {formData.agentEnabled && (
            <fieldset className="space-y-3 mt-2" data-testid="agent-thresholds">
              <legend className="text-sm font-medium text-gray-300 mb-1">Alert thresholds (% used, 0 turns a level off)</legend>
              <p className="text-xs text-gray-500">
                Over <strong>warn</strong> the monitor turns degraded, over <strong>crit</strong> it is down.
                Run <code className="text-amber-300">anubis agent</code> on the server with this monitor's ping token;
                the interval below is how often it should send samples.
              </p>
              <div className="grid grid-cols-[6rem_1fr_1fr] gap-2 items-center text-sm">
                <span />
                <span className="text-gray-500">Warn</span>
                <span className="text-gray-500">Crit</span>
                {([
                  ['CPU', 'agentCpuWarn', 'agentCpuCrit'],
                  ['Memory', 'agentMemoryWarn', 'agentMemoryCrit'],
                  ['Disk (each mount)', 'agentDiskWarn', 'agentDiskCrit'],
                ] as const).map(([label, warnKey, critKey]) => (
                  <Fragment key={label}>
                    <span className="text-gray-300">{label}</span>
                    {([[warnKey, 'warn'], [critKey, 'crit']] as const).map(([key, level]) => (
                      <input
                        key={key}
                        type="number"
                        min="0"
                        max="100"
                        step="1"
                        aria-label={`${label} ${level} percent`}
                        value={formData[key]}
                        onChange={(e) => setFormData({ ...formData, [key]: parseInt(e.target.value) || 0 })}
                        className="w-full bg-gray-950 border border-gray-700 rounded-xl px-3 py-2 text-white focus:outline-none focus:border-amber-500/50"
                      />
                    ))}
                  </Fragment>
                ))}
              </div>
              <div>
                <label htmlFor="agent-for" className="block text-sm font-medium text-gray-300 mb-2">
                  CPU and memory must stay over a level for (minutes)
                </label>
                <input
                  id="agent-for"
                  type="number"
                  step="any"
                  min="0"
                  max="1440"
                  value={formData.agentForMinutes}
                  onChange={(e) => setFormData({ ...formData, agentForMinutes: Number(e.target.value) || 0 })}
                  className="w-full bg-gray-950 border border-gray-700 rounded-xl px-4 py-3 text-white focus:outline-none focus:border-amber-500/50"
                />
                <p className="text-xs text-gray-500 mt-1">So a short spike does not alert. Disk has no delay.</p>
              </div>
            </fieldset>
          )}
        </div>
      )}
    </div>
  )
}
