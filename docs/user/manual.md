# AnubisWatch User Manual

## Table of Contents

1. [Getting Started](#getting-started)
2. [Dashboard Overview](#dashboard-overview)
3. [Managing Souls](#managing-souls)
4. [Alerting](#alerting)
5. [Synthetic Monitoring](#synthetic-monitoring)
6. [Cluster Management](#cluster-management)
7. [Status Pages](#status-pages)
8. [Maintenance Windows](#maintenance-windows)
9. [Troubleshooting](#troubleshooting)

## Getting Started

### First Login

1. Open your browser and navigate to `http://localhost:8080`
2. Login with the admin credentials from your configuration:
   - Email: `admin@anubis.watch`
   - Password: the value of `auth.local.admin_password` or `ANUBIS_ADMIN_PASSWORD`
3. Use a strong unique password before exposing the dashboard.

### Dashboard Overview

The AnubisWatch dashboard ("Hall of Ma'at") provides a complete overview of your monitoring infrastructure:

| Page | What it is for |
|---|---|
| Overview | The state of everything you monitor, problems first |
| Monitors | The services you check; add, pause and edit them here |
| Checks | The latest check results, from the last 24 hours |
| Alerts | Rules (when you are alerted) and channels (where alerts go) |
| Incidents | Problems the alert rules found: cause, duration, acknowledge, resolve |
| Maintenance | Planned work during which no alerts are sent |
| Reports | Uptime against a target for a period |
| Journeys | Checks made of several steps |
| Dashboards | Your own charts |
| Cluster | The servers that share the monitoring (experimental) |
| Status Pages | Public pages for your users |
| Settings | Account, members, notifications and storage |

A new installation shows three steps on the Overview page: add a monitor, add a
notification channel, choose when to be alerted.

The small names beside the pages (Essence, Weighings, ...) are decoration. The
API, CLI and configuration files call a monitor a **soul** and a check result a
**judgment**.

## Managing Monitors (Souls)

### What is a Soul?

A Soul represents a monitored target - it could be a website, API endpoint, database, or any service you want to monitor.

### Creating a Soul

1. Open **Monitors** in the sidebar
2. Click **Add Monitor**
3. Fill in the form:
   - **Name**: Human-readable name
   - **Type**: HTTP, TCP, DNS, ICMP, etc.
   - **Target**: URL, IP address, or hostname
   - **Interval**: How often to check (default: 60s)
   - **Timeout**: Maximum wait time (default: 10s)

#### HTTP Soul Example

```yaml
Name: API Health Check
Type: HTTP
Target: https://api.example.com/health
Interval: 30 seconds
Timeout: 5 seconds
HTTP Config:
  Method: GET
  Headers:
    Authorization: Bearer ${API_TOKEN}
  Valid Status: [200, 204]
  Follow Redirects: true
  Verify TLS: true
```

#### TCP Soul Example

```yaml
Name: Database Connection
Type: TCP
Target: db.internal:5432
Interval: 60 seconds
Timeout: 3 seconds
```

### Soul Status

| Status | Icon | Meaning |
|--------|------|---------|
| Alive | 🟢 | Service is healthy |
| Dead | 🔴 | Service is failing |
| Degraded | 🟡 | Service has issues |
| Unknown | ⚪ | Not yet checked |
| Embalmed | ⚫ | Maintenance mode |

### Bulk Operations

```bash
# Import souls from JSON
anubis souls import souls.json

# Export souls to JSON
anubis export souls > backup.json

# Quick-add from CLI (after `anubis login`)
anubis watch https://example.com --name "Example Site"
anubis watch db.example.com:5432 --name "Database"   # host:port is a TCP check
```

## Alerting

### Alert Channels

AnubisWatch supports multiple notification channels:

#### Email

```yaml
Name: Engineering Team
Type: Email
Config:
  Recipients:
    - oncall@example.com
    - alerts@example.com
  SMTP: Default
```

#### Slack

```yaml
Name: #alerts Slack
Type: Slack
Config:
  Webhook URL: https://hooks.slack.com/services/...
  Channel: #alerts
  Username: AnubisWatch
```

#### Webhook

```yaml
Name: PagerDuty
Type: Webhook
Config:
  URL: https://events.pagerduty.com/v2/enqueue
  Method: POST
  Headers:
    Authorization: Token token=${PD_TOKEN}
```

### Alert Rules

A rule says when to alert and whom to notify. Under **Alerts**, create a rule
and choose one of these conditions:

| Alert when | Fires |
|------------|-------|
| Monitor or journey is down | After a number of failed checks in a row |
| Response is slow | When one check takes longer than a limit |
| Too many failed checks | When a share of the checks in a period fail |
| Certificate expires soon | When a TLS certificate has fewer days left than a limit |

A rule made in the dashboard covers every monitor and journey of the workspace.
Rules for chosen monitors, tags or types, and further conditions, can be set in
the config file or through the API: see
[CONFIGURATION.md](../CONFIGURATION.md#alert-rules-verdicts).

### Incident Management

When a rule fires, an incident opens:

1. **Acknowledge**: "I'm working on this". Escalation stops
2. **Resolve**: "It is fixed". Rules with automatic resolving do this when the
   monitor or journey recovers

## Dashboards

A dashboard shows the numbers you choose on one page.

1. Under **Dashboards**, click **New Dashboard**. Start empty or from a template
2. Click **Edit**, then **Add Widget**
3. Choose what to **show** (uptime, response time, failed checks, monitors by
   status and more), **as** what, for which **monitor** and **period**

In edit mode widgets can be changed, moved and deleted, and **Settings** changes
the name and how often the dashboard refreshes. Editing needs permission to
change settings; everyone in the workspace can look.

## Synthetic Monitoring

### What are Journeys?

Journeys are multi-step synthetic tests that simulate user workflows.

### Creating a Journey

Navigate to **Journeys** and click **Create Journey**. This one signs in and
then opens the account page:

1. **Add Step**, method `POST`, target `https://shop.example.com/api/login`.
   Type the request body, such as `{"user": "test", "password": "..."}`, and add
   the header `Content-Type: application/json`
2. Under **Save from the response for later steps**, add a value named `token`,
   from the JSON body, at `data.token`
3. **Add Step**, target `https://shop.example.com/api/me`, with the header
   `Authorization: Bearer ${token}`
4. Under **The step passes when**, choose what to check in the response

Cookies set by one step are sent by the next ones. Steps run in order; after a
failed step the rest is skipped unless **Continue on failure** is on. The clock
icon on a journey's card opens its run history, which says why a step failed.

Header values and request bodies may hold secrets, so an edited journey shows
them as `[REDACTED]`. Leave that text in place to keep the stored value.

Alert rules cover journeys too: a "Monitor or journey is down" rule notifies you
when a journey keeps failing, names the step that failed, and tells you when it
works again. Runs you start by hand do not alert. Slow-response and certificate
rules look at single checks and leave journeys out; add a response time check to
a step instead.

### What a Step Can Check

| Check | Compares |
|-------|----------|
| Status code | The HTTP status. Without this check a step accepts only 200 |
| Body | Whether the response contains a text, or does not |
| JSON value | The value at a path such as `data.items[0].id` (`$.data.items[0].id` also works) |
| Header | A response header, such as `content-type` |
| Response time (ms) | How long the step took |

## Cluster Management

### Viewing Cluster Status

Navigate to **Necropolis** in the sidebar to see:

- Current leader
- Node status
- Term number
- Peer count
- Network latency

### Adding a Node

```bash
# On new node
anubis serve --join <leader-ip>:7946 --node-id node-4

# Or via API (leader only)
curl -X POST http://leader:8080/api/v1/cluster/peers \
  -H "Authorization: Bearer $TOKEN" \
  -d '{"id": "node-4", "address": "10.0.0.4:7946"}'
```

### Removing a Node

```bash
# Via CLI
anubis banish node-4

# Via API
curl -X DELETE http://leader:8080/api/v1/cluster/peers/node-4 \
  -H "Authorization: Bearer $TOKEN"
```

### Work Distribution

The cluster automatically distributes souls across nodes:

- **Round Robin**: Even distribution
- **Region Aware**: Geographically optimal
- **Redundant**: Multiple nodes per soul

View current distribution in the Necropolis dashboard.

## Status Pages

### Creating a Status Page

1. Open **Status Pages** in the sidebar and click **Create Page**
2. Enter a name. The address (`/status/<address>`) follows it until you edit it
3. Choose who may open the page:
   - **Public**: anyone with the link
   - **Private**: signed-in users of the workspace
   - **Password protected**: anyone who knows the page's password
4. Choose a dark or light theme and the services to show

Clear **Enabled** to take a page offline; its address then answers 404.

The page shows the state of each service, the uptime of the last 90 days and
the incidents and maintenance you post with the page's warning-sign button.
Services inside an active maintenance window appear as "Under maintenance".
Checks during a window do not count in the page's uptime, as in the SLA
figures under **Reports**. Keep a finished window in the list: deleting or
disabling it brings its failures back.

### Subscription

- RSS: linked at the bottom of the page, `/status/<address>/feed.xml`
- Email: offered when outgoing mail (`mail` and `server.public_url`) is
  configured on the server. A visitor confirms the address through a link, then
  gets the incidents and maintenance you post on the page, and outages of its
  services that an alert rule covers. Without a rule for a service nobody is
  told when it goes down

## Maintenance Windows

No alerts are sent for the chosen services while a window is active, and open
incidents are not escalated until it ends (the same goes for a paused monitor). A service
that is still down when the window ends alerts at its next check. A recurring
window repeats daily, weekly or monthly at the time of its first occurrence.

## Troubleshooting

### Common Issues

#### Service Won't Start

```bash
# Check logs
journalctl -u anubis -f

# Verify configuration
anubis config validate

# Check port availability
netstat -tlnp | grep 8080
netstat -tlnp | grep 7946
```

#### Node Can't Join Cluster

1. Verify network connectivity:
   ```bash
   telnet <leader-ip> 7946
   ```

2. Check firewall rules
3. Verify advertise address is correct
4. Check logs for "connection refused" errors

#### High Memory Usage

1. Reduce check frequency
2. Decrease retention period
3. Enable sampling for high-volume souls
4. Check for goroutine leaks:
   ```bash
   curl http://localhost:8080/debug/pprof/goroutine
   ```

#### Alerts Not Firing

1. Verify alert channel configuration
2. Check rule syntax
3. Ensure cooldown period has passed
4. Review alert logs:
   ```bash
   grep "alert" /var/log/anubis.log
   ```

### Debug Commands

```bash
# System status
anubis judge

# Cluster status
anubis necropolis

# Export soul definitions
anubis souls export --format json

# Current judgments
anubis judge

# Force check
anubis check <soul-id>

# Export metrics
curl http://localhost:8080/metrics

# Health checks
curl http://localhost:8080/health
curl http://localhost:8080/ready
```

### Getting Help

- **Documentation**: https://github.com/AnubisWatch/AnubisWatch/tree/main/docs
- **GitHub Issues**: https://github.com/AnubisWatch/AnubisWatch/issues
- **Community**: https://discord.gg/anubiswatch
- **Email**: support@anubis.watch
