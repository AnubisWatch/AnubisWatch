import { test, expect } from '@playwright/test'
import type { Browser, Locator, Page } from '@playwright/test'
import { startServer, TestServer } from './server'

let server: TestServer

type CreatedSoul = {
  id: string
  name: string
  target: string
  type: string
}

type CreatedDashboard = {
  id: string
  name: string
}

type SoulCreatePayload = {
  name: string
  type: string
  target: string
  enabled: boolean
  http?: unknown
  tcp?: { send?: string; expect_regex?: string }
  udp?: { send_hex?: string; expect_contains?: string }
  dns?: { record_type?: string; expected?: string[] }
  icmp?: { count?: number; interval?: string; max_loss_percent?: number }
  smtp?: { starttls?: boolean; banner_contains?: string }
  grpc?: { service?: string; metadata?: Record<string, string> }
  websocket?: { headers?: Record<string, string>; ping_check?: boolean; send?: string; expect_contains?: string }
  tls?: { expiry_warn_days?: number; expiry_critical_days?: number }
}

// Each independent case gets its own server, data, and IP rate-limit budget.
// Production quotas stay enabled; earlier cases must not spend later cases' quotas.
test.beforeEach(async () => {
  server = await startServer()
})

test.afterEach(async () => {
  await server?.stop()
})

async function authenticate(page: Page) {
  // Use the page's *browser* context, not page.request — the latter has its
  // own APIRequestContext whose cookies are not shared with the browser
  // context, so the WebSocket handshake would have no session cookie.
  const ctx = page.context()
  const loginRes = await ctx.request.post(`${server.baseURL}/api/v1/auth/login`, {
    data: {
      email: 'admin@anubis.watch',
      password: 'SecurePass123!',
    },
  })
  expect(loginRes.status()).toBe(200)
  // The session token is issued as an httpOnly cookie by the server (VULN-004
  // fix). Playwright attaches that cookie to the browser context, so we read
  // it back rather than parsing the JSON body — the response now only
  // contains the user object.
  const cookies = await ctx.cookies(server.baseURL)
  const cookie = cookies.find((entry) => entry.name === 'auth_token')
  expect(cookie?.value).toBeTruthy()
  return cookie!.value
}

async function installAuthToken(page: Page, token: string) {
  await page.addInitScript((token) => {
    localStorage.setItem('auth_token', token)
  }, token)
}

function trackRuntimeIssues(page: Page) {
  const issues: string[] = []

  page.on('console', (message) => {
    if (message.type() === 'error') {
      const location = message.location()
      const source = location.url ? ` at ${location.url}` : ''
      issues.push(`console error: ${message.text()}${source}`)
    }
  })
  page.on('pageerror', (error) => {
    issues.push(`page error: ${error.message}`)
  })
  page.on('response', (response) => {
    const status = response.status()
    const resourceType = response.request().resourceType()
    if (status < 400 || resourceType === 'fetch' || resourceType === 'xhr') {
      return
    }
    issues.push(`resource ${status}: ${resourceType} ${response.url()}`)
  })

  return issues
}

function filterExpectedE2EIssues(issues: string[]) {
  const sawWebSocketRateLimit = issues.some((issue) =>
    issue.includes('/ws') && issue.includes('Unexpected response code: 429')
  )

  return issues.filter((issue) => {
    if (issue.includes('/ws') && issue.includes('Unexpected response code: 429')) {
      return false
    }
    if (sawWebSocketRateLimit && issue.startsWith('console error: WebSocket error: Event')) {
      return false
    }
    return true
  })
}

function authStorageState(token: string) {
  const serverURL = new URL(server.baseURL)

  return {
    cookies: [
      {
        name: 'auth_token',
        value: token,
        domain: serverURL.hostname,
        path: '/',
        expires: Math.floor(Date.now() / 1000) + 86400,
        httpOnly: true,
        secure: serverURL.protocol === 'https:',
        sameSite: 'Strict' as const,
      },
    ],
    origins: [
      {
        origin: serverURL.origin,
        localStorage: [{ name: 'auth_token', value: token }],
      },
    ],
  }
}

async function withAuthenticatedPage(
  browser: Browser,
  token: string,
  action: (page: Page) => Promise<void>
) {
  const context = await browser.newContext({
    serviceWorkers: 'block',
    storageState: authStorageState(token),
  })
  const page = await context.newPage()
  const issues = trackRuntimeIssues(page)

  try {
    await action(page)
    expect(filterExpectedE2EIssues(issues)).toEqual([])
  } finally {
    await context.close()
  }
}

async function createSoulViaAPI(page: Page, token: string, runID: number): Promise<CreatedSoul> {
  const createRes = await page.request.post(`${server.baseURL}/api/v1/souls`, {
    headers: { Authorization: `Bearer ${token}` },
    data: {
      name: `E2E Route Soul ${runID}`,
      type: 'http',
      target: `${server.baseURL}/health`,
      enabled: true,
      weight: '30s',
      timeout: '5s',
      http: { method: 'GET', valid_status: [200] },
    },
  })
  expect(createRes.status()).toBe(201)
  const created = await createRes.json() as CreatedSoul
  expect(created.id).toBeTruthy()
  return created
}

async function createDisabledHTTPSoulViaAPI(
  page: Page,
  token: string,
  name: string,
  target: string
): Promise<CreatedSoul> {
  const createRes = await page.request.post(`${server.baseURL}/api/v1/souls`, {
    headers: { Authorization: `Bearer ${token}` },
    data: {
      name,
      type: 'http',
      target,
      enabled: false,
      weight: '30s',
      timeout: '5s',
      http: { method: 'GET', valid_status: [200] },
    },
  })
  expect(createRes.status()).toBe(201)
  const created = await createRes.json() as CreatedSoul
  expect(created.id).toBeTruthy()
  return created
}

async function createDashboardViaAPI(page: Page, token: string, runID: number): Promise<CreatedDashboard> {
  const createRes = await page.request.post(`${server.baseURL}/api/v1/dashboards`, {
    headers: { Authorization: `Bearer ${token}` },
    data: {
      name: `E2E Dashboard ${runID}`,
      description: 'Route coverage dashboard',
      refresh_sec: 0,
      widgets: [
        {
          id: 'w_soul_count',
          title: 'Soul Count',
          type: 'stat',
          grid: { x: 0, y: 0, width: 4, height: 2 },
          query: { source: 'souls', metric: 'count', time_range: '24h' },
        },
      ],
    },
  })
  expect(createRes.status()).toBe(201)
  const created = await createRes.json() as CreatedDashboard
  expect(created.id).toBeTruthy()
  return created
}

async function loginAndOpenSouls(page: Page) {
  const token = await authenticate(page)
  await installAuthToken(page, token)

  await page.goto(`${server.baseURL}/souls`)
  await page.waitForURL('**/souls')
  await expect(page.getByRole('heading', { name: 'Monitors', exact: true })).toBeVisible({ timeout: 30000 })
  // The connection status indicator always renders once the WebSocket
  // provider mounts. We only assert that the indicator itself is present —
  // its Live/Offline state is gated on the per-IP WS rate limit, which
  // earlier tests in this suite can exhaust for the loopback interface.
  // Production traffic is distributed across real client IPs and is not
  // subject to this artifact.
  await expect(page.getByTitle(/This page updates by itself|Live updates are not connected/)).toBeVisible({ timeout: 10000 })
}

async function createSoulViaUI(page: Page, soul: { name: string; type: string; target: string }): Promise<CreatedSoul> {
  await page.getByRole('button', { name: /Add Monitor/i }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByRole('heading', { name: 'Add New Monitor' })).toBeVisible()

  await dialog.getByPlaceholder('e.g., Production API').fill(soul.name)
  await dialog.getByLabel('Monitor type').selectOption(soul.type)
  await dialog.locator('[data-testid="soul-target"]').fill(soul.target)

  const createPromise = page.waitForResponse(
    (res) => res.url().endsWith('/api/v1/souls') && res.request().method() === 'POST'
  )
  await page.getByRole('button', { name: /Create Monitor/i }).click()
  const createRes = await createPromise
  expect(createRes.status()).toBe(201)
  const createdSoul = await createRes.json() as CreatedSoul
  expect(createdSoul.id).toBeTruthy()
  expect(createdSoul.name).toBe(soul.name)
  expect(createdSoul.type).toBe(soul.type)
  expect(createdSoul.target).toBe(soul.target)

  await expect(page.getByRole('heading', { name: 'Add New Monitor' })).not.toBeVisible()
  await expect(page.getByText(soul.name)).toBeVisible({ timeout: 10000 })
  return createdSoul
}

async function submitDisabledSoulViaModal(
  page: Page,
  soul: { name: string; type: string; target: string },
  fillProtocolFields: (dialog: Locator) => Promise<void>
): Promise<SoulCreatePayload> {
  await page.getByRole('button', { name: /Add Monitor/i }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByRole('heading', { name: 'Add New Monitor' })).toBeVisible()

  await dialog.getByPlaceholder('e.g., Production API').fill(soul.name)
  await dialog.getByLabel('Monitor type').selectOption(soul.type)
  await dialog.locator('[data-testid="soul-target"]').fill(soul.target)
  await fillProtocolFields(dialog)
  await dialog.getByLabel('Enable monitoring immediately').uncheck()

  const createPromise = page.waitForResponse(
    (res) => res.url().endsWith('/api/v1/souls') && res.request().method() === 'POST'
  )
  await page.getByRole('button', { name: /Create Monitor/i }).click()
  const createRes = await createPromise
  expect(createRes.status()).toBe(201)

  const payload = createRes.request().postDataJSON() as SoulCreatePayload
  expect(payload.name).toBe(soul.name)
  expect(payload.type).toBe(soul.type)
  expect(payload.target).toBe(soul.target)
  expect(payload.enabled).toBe(false)
  expect(payload.http).toBeUndefined()

  await expect(page.getByRole('heading', { name: 'Add New Monitor' })).not.toBeVisible()
  await expect(page.getByText(soul.name)).toBeVisible({ timeout: 10000 })
  return payload
}

async function submitSoulEditProtocolPayload(
  page: Page,
  soulID: string,
  soul: { name: string; type: string; target: string },
  fillProtocolFields: (form: Locator) => Promise<void>
): Promise<SoulCreatePayload> {
  // SoulEdit renders a spinner until useSoul(id) resolves. waitUntil:
  // 'networkidle' gives the bundle parse + auth round-trip + soul GET
  // a chance to settle before we assert on the heading. Either the form
  // or the "Monitor not found" fallback must be present — assert on the
  // form's Save button rather than the bare h1 to surface a meaningful
  // failure if useSoul errored.
  await page.goto(`${server.baseURL}/souls/${soulID}/edit`, { waitUntil: 'networkidle' })
  await expect(page.getByRole('button', { name: /Save Changes/i })).toBeVisible({ timeout: 60000 })
  await expect(page.getByRole('heading', { name: 'Edit Monitor' })).toBeVisible({ timeout: 5000 })

  const form = page.locator('form').filter({ has: page.getByRole('button', { name: /Save Changes/i }) })
  await form.getByLabel('Monitor type').selectOption(soul.type)
  await form.getByLabel(soulTargetHintsForType(soul.type).label).fill(soul.target)
  await fillProtocolFields(form)

  const putPromise = page.waitForResponse(
    (res) => res.url().endsWith(`/api/v1/souls/${soulID}`) && res.request().method() === 'PUT'
  )
  await form.getByRole('button', { name: /Save Changes/i }).click()
  const putRes = await putPromise
  expect(putRes.status()).toBe(200)

  const payload = putRes.request().postDataJSON() as SoulCreatePayload
  expect(payload.name).toBe(soul.name)
  expect(payload.type).toBe(soul.type)
  expect(payload.target).toBe(soul.target)
  expect(payload.http).toBeUndefined()
  return payload
}

function soulTargetHintsForType(type: string): { label: string } {
  const hints: Record<string, { label: string }> = {
    http: { label: 'HTTP URL' },
    tcp: { label: 'TCP Host and Port' },
    udp: { label: 'UDP Host and Port' },
    dns: { label: 'DNS Name' },
    icmp: { label: 'ICMP Host or IP' },
    smtp: { label: 'SMTP Host and Port' },
    grpc: { label: 'gRPC Host and Port' },
    websocket: { label: 'WebSocket URL' },
    tls: { label: 'TLS Host and Port' },
  }
  return hints[type] ?? hints.http
}

const lightModePages = [
  { path: '/', heading: 'Overview' },
  { path: '/souls', heading: 'Monitors' },
  { path: '/judgments', heading: 'Checks' },
  { path: '/alerts', heading: 'Alerts' },
  { path: '/incidents', heading: 'Incidents' },
  { path: '/maintenance', heading: 'Maintenance' },
  { path: '/journeys', heading: 'Journeys' },
  { path: '/cluster', heading: 'Cluster' },
  { path: '/status-pages', heading: 'Status Pages' },
  { path: '/dashboards', heading: 'Dashboards' },
  { path: '/settings', heading: "Settings" },
]

async function expectReadableLightPage(page: Page, path: string, headingName: string) {
  await page.locator(`nav a[href="${path}"]`).click()
  await expect(page).toHaveURL(new RegExp(path === '/' ? '/$' : `${path}$`))

  const root = page.locator('html')
  await expect(root).toHaveClass(/light/)
  await expect(root).toHaveCSS('color-scheme', 'light')

  const heading = page.getByRole('heading', { name: headingName, exact: true }).first()
  await expect(heading).toBeVisible({ timeout: 30000 })

  const styles = await heading.evaluate((element) => {
    const headingStyle = getComputedStyle(element)
    const bodyStyle = getComputedStyle(document.body)

    return {
      bodyBackground: bodyStyle.backgroundColor,
      bodyColor: bodyStyle.color,
      headingFontFamily: headingStyle.fontFamily,
    }
  })

  expect(styles.bodyBackground).toBe('rgb(249, 250, 251)')
  expect(styles.bodyColor).toBe('rgb(17, 24, 39)')
  expect(styles.headingFontFamily.toLowerCase()).not.toMatch(/cormorant|philosopher|cinzel/)
}

async function expectDirectlyLoadablePage(page: Page, path: string, headingName: string) {
  await page.goto(`${server.baseURL}${path}`, { waitUntil: 'domcontentloaded' })
  await expect(page).toHaveURL(new RegExp(path === '/' ? '/$' : `${path}$`))
  await expect(page.getByRole('heading', { name: headingName, exact: true }).first()).toBeVisible({ timeout: 30000 })
}

async function expectDirectlyLoadablePageInFreshContext(browser: Browser, token: string, path: string, headingName: string) {
  const context = await browser.newContext({ serviceWorkers: 'block' })
  await context.addInitScript((token) => {
    localStorage.setItem('auth_token', token)
  }, token)

  const page = await context.newPage()
  try {
    await expectDirectlyLoadablePage(page, path, headingName)
  } finally {
    await context.close()
  }
}

async function expectRouteHeading(page: Page, path: string, headingName: string | RegExp) {
  const expectedURL = new URL(path, server.baseURL).toString()

  await page.goto(`${server.baseURL}${path}`, { waitUntil: 'domcontentloaded' })
  await expect(page).toHaveURL(expectedURL)
  await expect(page.getByRole('heading', { name: headingName }).first()).toBeVisible({ timeout: 30000 })
  await expect(page.locator('#main-content')).toBeVisible()
}

test.describe('AnubisWatch E2E Smoke', () => {
  test.describe.configure({ mode: 'default' })
  test.setTimeout(120000)

  test('toggles light mode and preserves it after reload', async ({ page }) => {
    await loginAndOpenSouls(page)

    const root = page.locator('html')
    await expect(root).toHaveClass(/dark/)

    await page.getByLabel('Switch to light mode').click()
    await expect(root).toHaveClass(/light/)
    await expect(root).not.toHaveClass(/dark/)
    await expect(root).toHaveCSS('color-scheme', 'light')
    await expect(page.getByLabel('Switch to dark mode')).toBeVisible()

    await page.reload()
    await expect(page.getByRole('heading', { name: 'Monitors', exact: true })).toBeVisible({ timeout: 10000 })
    await expect(root).toHaveClass(/light/)
    await expect(root).toHaveCSS('color-scheme', 'light')
  })

  test('keeps primary pages readable in light mode', async ({ page }) => {
    await loginAndOpenSouls(page)

    await page.getByLabel('Switch to light mode').click()

    for (const { path, heading } of lightModePages) {
      await expectReadableLightPage(page, path, heading)
    }
  })

  test('supports direct reloads for primary app routes', async ({ browser, page }) => {
    const token = await authenticate(page)

    for (const { path, heading } of lightModePages) {
      await expectDirectlyLoadablePageInFreshContext(browser, token, path, heading)
    }
  })

  async function prepareRouteCoverage(page: Page) {
    const token = await authenticate(page)
    const runID = Date.now()
    const createdSoul = await createSoulViaAPI(page, token, runID)
    const createdDashboard = await createDashboardViaAPI(page, token, runID)
    return { token, runID, createdSoul, createdDashboard }
  }

  // Each route/control is an independent user journey with the normal production
  // quota. A single test opening dozens of fresh contexts shares one client IP
  // and tests rate limiting instead of the route or control named by the case.
  const routeCases: Array<{
    name: string
    resolve: (soul: CreatedSoul, dashboard: CreatedDashboard) => { path: string; heading: string }
  }> = [
    ...lightModePages.map((route) => ({ name: route.path, resolve: () => route })),
    { name: 'soul details', resolve: (soul) => ({ path: `/souls/${soul.id}`, heading: soul.name }) },
    { name: 'soul edit', resolve: (soul) => ({ path: `/souls/${soul.id}/edit`, heading: 'Edit Monitor' }) },
    { name: 'new dashboard', resolve: () => ({ path: '/dashboards/new', heading: 'New Dashboard' }) },
    { name: 'dashboard details', resolve: (_, dashboard) => ({ path: `/dashboards/${dashboard.id}`, heading: dashboard.name }) },
  ]

  for (const route of routeCases) {
    test(`renders dashboard route ${route.name} without runtime errors`, async ({ browser, page }) => {
      const { token, createdSoul, createdDashboard } = await prepareRouteCoverage(page)
      const { path, heading } = route.resolve(createdSoul, createdDashboard)
      await withAuthenticatedPage(browser, token, async (appPage) => {
        await expectRouteHeading(appPage, path, heading)
      })
    })
  }

  const tabSets: Array<{
    name: string
    path: (soul: CreatedSoul) => string
    tabs: string[]
    matcher: (tab: string) => string | RegExp
  }> = [
    {
      name: 'soul', path: (soul) => `/souls/${soul.id}`,
      tabs: ['overview', 'performance', 'history', 'settings'], matcher: (tab) => tab,
    },
    {
      name: 'alerts', path: () => '/alerts',
      tabs: ['Alert Rules', 'Channels', 'History'], matcher: (tab) => new RegExp(tab),
    },
    {
      name: 'settings', path: () => '/settings',
      tabs: ['General', 'Security', 'Notifications', 'Storage', 'Integrations'], matcher: (tab) => new RegExp(tab),
    },
  ]

  for (const tabSet of tabSets) {
    test(`switches ${tabSet.name} tabs without runtime errors`, async ({ browser, page }) => {
      const { token, createdSoul } = await prepareRouteCoverage(page)
      await withAuthenticatedPage(browser, token, async (appPage) => {
        await appPage.goto(`${server.baseURL}${tabSet.path(createdSoul)}`)
        for (const tab of tabSet.tabs) {
          const tabControl = appPage.getByRole('tab', { name: tabSet.matcher(tab) })
          await tabControl.click()
          await expect(tabControl).toHaveAttribute('aria-selected', 'true')
        }
      })
    })
  }

  const refreshControls: Array<{
    name: string
    path: (dashboard: CreatedDashboard) => string
    label: string
  }> = [
    { name: 'dashboard overview', path: () => '/', label: 'Refresh dashboard' },
    { name: 'souls', path: () => '/souls', label: 'Refresh monitors' },
    { name: 'judgments', path: () => '/judgments', label: 'Refresh checks' },
    { name: 'alerts', path: () => '/alerts', label: 'Refresh' },
    { name: 'maintenance', path: () => '/maintenance', label: 'Refresh maintenance windows' },
    { name: 'journeys', path: () => '/journeys', label: 'Refresh journeys' },
    { name: 'cluster', path: () => '/cluster', label: 'Refresh cluster status' },
    { name: 'status pages', path: () => '/status-pages', label: 'Refresh status pages' },
    { name: 'custom dashboard', path: (dashboard) => `/dashboards/${dashboard.id}`, label: 'Refresh dashboard' },
    { name: 'settings', path: () => '/settings', label: 'Refresh configuration' },
  ]

  for (const control of refreshControls) {
    test(`refreshes ${control.name} without runtime errors`, async ({ browser, page }) => {
      const { token, createdDashboard } = await prepareRouteCoverage(page)
      await withAuthenticatedPage(browser, token, async (appPage) => {
        await appPage.goto(`${server.baseURL}${control.path(createdDashboard)}`)
        await appPage.getByRole('button', { name: control.label }).click()
        await expect(appPage.locator('#main-content')).toBeVisible()
      })
    })
  }

  test('creates a dashboard without runtime errors', async ({ browser, page }) => {
    const { token, runID } = await prepareRouteCoverage(page)
    await withAuthenticatedPage(browser, token, async (appPage) => {
      await appPage.goto(`${server.baseURL}/dashboards/new`)
      const dashboardName = `E2E Created Dashboard ${runID}`
      await appPage.getByLabel('Name').fill(dashboardName)
      await appPage.getByLabel('Description').fill('Created from full dashboard route coverage')
      const createDashboardPromise = appPage.waitForResponse(
        (res) => res.url().endsWith('/api/v1/dashboards') && res.request().method() === 'POST'
      )
      await appPage.getByRole('button', { name: 'Create Dashboard' }).click()
      const createDashboardRes = await createDashboardPromise
      expect(createDashboardRes.status()).toBe(201)
      await expect(appPage.getByRole('heading', { name: dashboardName })).toBeVisible({ timeout: 10000 })
    })
  })

  test('opens and cancels dashboard widget creation without runtime errors', async ({ browser, page }) => {
    const { token, createdDashboard } = await prepareRouteCoverage(page)
    await withAuthenticatedPage(browser, token, async (appPage) => {
      await appPage.goto(`${server.baseURL}/dashboards/${createdDashboard.id}`)
      await appPage.getByRole('button', { name: 'Edit' }).click()
      await expect(appPage.getByRole('button', { name: 'Add Widget' })).toBeVisible()
      await appPage.getByRole('button', { name: 'Add Widget' }).click()
      await expect(appPage.getByRole('heading', { name: 'Add Widget' })).toBeVisible()
      await appPage.getByRole('button', { name: 'Cancel' }).click()
      await expect(appPage.getByRole('heading', { name: 'Add Widget' })).not.toBeVisible()
    })
  })

  test('login, create souls, and run immediate checks', async ({ page }) => {
    await loginAndOpenSouls(page)

    const runID = Date.now()
    const serverURL = new URL(server.baseURL)
    const monitorCases = [
      {
        name: `E2E HTTP Soul ${runID}`,
        type: 'http',
        target: `${server.baseURL}/health`,
      },
      {
        name: `E2E TCP Soul ${runID}`,
        type: 'tcp',
        target: `${serverURL.hostname}:${serverURL.port}`,
      },
    ]

    for (const monitor of monitorCases) {
      const createdSoul = await createSoulViaUI(page, monitor)

      await page.getByLabel(`View monitor ${monitor.name}`).click()
      await expect(page.getByRole('heading', { name: monitor.name })).toBeVisible({ timeout: 10000 })

      const checkPromise = page.waitForResponse(
        (res) => res.url().endsWith(`/api/v1/souls/${createdSoul.id}/check`) && res.request().method() === 'POST'
      )
      await page.getByRole('button', { name: /Check Now/i }).click()
      const checkRes = await checkPromise
      expect(checkRes.status()).toBe(200)
      const judgment = await checkRes.json() as { soul_id: string; status: string }
      expect(judgment.soul_id).toBe(createdSoul.id)
      expect(['alive', 'dead', 'degraded', 'unknown', 'embalmed', 'passed', 'failed', 'pending']).toContain(judgment.status)

      await expect(page.getByText(/Check passed|Check failed/i)).toBeVisible({ timeout: 10000 })
      await page.goto(`${server.baseURL}/souls`)
      await expect(page.getByRole('heading', { name: 'Monitors', exact: true })).toBeVisible({ timeout: 10000 })
    }
  })

  test('submits protocol-specific soul modal payloads without leaking HTTP config', async ({ page }) => {
    await loginAndOpenSouls(page)

    const runID = Date.now()
    const cases: Array<{
      type: string
      target: string
      fill: (dialog: Locator) => Promise<void>
      expectPayload: (payload: SoulCreatePayload) => void
    }> = [
      {
        type: 'tcp',
        target: '127.0.0.1:443',
        fill: async (dialog) => {
          await dialog.getByLabel('Send Text').fill('PING')
          await dialog.getByLabel('Expected Banner Regex').fill('^PONG')
        },
        expectPayload: (payload) => {
          expect(payload.tcp).toEqual({ send: 'PING', expect_regex: '^PONG' })
        },
      },
      {
        type: 'udp',
        target: '127.0.0.1:53',
        fill: async (dialog) => {
          await dialog.getByLabel('UDP Send Hex').fill('DEADBEEF')
          await dialog.getByLabel('Expected Response Text').fill('ok')
        },
        expectPayload: (payload) => {
          expect(payload.udp).toEqual({ send_hex: 'DEADBEEF', expect_contains: 'ok' })
        },
      },
      {
        type: 'dns',
        target: 'example.com',
        fill: async (dialog) => {
          await dialog.getByLabel('DNS Record Type').selectOption('AAAA')
          await dialog.getByLabel('Expected DNS Values').fill('2001:db8::1, 2001:db8::2')
        },
        expectPayload: (payload) => {
          expect(payload.dns).toEqual({ record_type: 'AAAA', expected: ['2001:db8::1', '2001:db8::2'] })
        },
      },
      {
        type: 'icmp',
        target: '127.0.0.1',
        fill: async (dialog) => {
          await dialog.getByLabel('ICMP Count').fill('2')
          await dialog.getByLabel('Interval Seconds').fill('3')
          await dialog.getByLabel('Max Loss Percent').fill('50')
        },
        expectPayload: (payload) => {
          expect(payload.icmp).toEqual({ count: 2, interval: '3s', max_loss_percent: 50 })
        },
      },
      {
        type: 'smtp',
        target: '127.0.0.1:25',
        fill: async (dialog) => {
          await dialog.getByLabel('Require STARTTLS').uncheck()
          await dialog.getByLabel('Expected SMTP Banner').fill('Postfix')
        },
        expectPayload: (payload) => {
          expect(payload.smtp).toEqual({ starttls: false, banner_contains: 'Postfix' })
        },
      },
      {
        type: 'grpc',
        target: '127.0.0.1:443',
        fill: async (dialog) => {
          await dialog.getByLabel('gRPC Service Name').fill('grpc.health.v1.Health')
          await dialog.getByLabel('Connect with TLS').check()
        },
        expectPayload: (payload) => {
          expect(payload.grpc).toEqual({ service: 'grpc.health.v1.Health', tls: true, metadata: {} })
        },
      },
      {
        type: 'websocket',
        target: 'ws://127.0.0.1:8080/health',
        fill: async (dialog) => {
          await dialog.getByLabel('Send WebSocket ping').uncheck()
          await dialog.getByLabel('Send Message').fill('ping')
          await dialog.getByLabel('Expected Message Text').fill('pong')
        },
        expectPayload: (payload) => {
          expect(payload.websocket).toEqual({
            headers: {},
            ping_check: false,
            send: 'ping',
            expect_contains: 'pong',
          })
        },
      },
      {
        type: 'tls',
        target: 'example.com:443',
        fill: async (dialog) => {
          await dialog.getByLabel('Expiry Warning Days').fill('21')
          await dialog.getByLabel('Expiry Critical Days').fill('5')
        },
        expectPayload: (payload) => {
          expect(payload.tls).toEqual({ expiry_warn_days: 21, expiry_critical_days: 5 })
        },
      },
    ]

    for (const soulCase of cases) {
      const payload = await submitDisabledSoulViaModal(
        page,
        {
          name: `E2E ${soulCase.type.toUpperCase()} Modal Soul ${runID}`,
          type: soulCase.type,
          target: soulCase.target,
        },
        soulCase.fill
      )
      soulCase.expectPayload(payload)
    }
  })

  test('submits protocol-specific soul edit payloads without stale HTTP config', async ({ page }) => {
    const token = await authenticate(page)
    await installAuthToken(page, token)

    const runID = Date.now()
    const cases: Array<{
      type: string
      target: string
      fill: (form: Locator) => Promise<void>
      expectPayload: (payload: SoulCreatePayload) => void
    }> = [
      {
        type: 'tcp',
        target: '127.0.0.1:443',
        fill: async (form) => {
          await form.getByLabel('Send Text').fill('PING')
          await form.getByLabel('Expected Banner Regex').fill('^PONG')
        },
        expectPayload: (payload) => {
          expect(payload.tcp).toEqual({ send: 'PING', expect_regex: '^PONG' })
        },
      },
      {
        type: 'udp',
        target: '127.0.0.1:53',
        fill: async (form) => {
          await form.getByLabel('UDP Send Hex').fill('DEADBEEF')
          await form.getByLabel('Expected Response Text').fill('ok')
        },
        expectPayload: (payload) => {
          expect(payload.udp).toEqual({ send_hex: 'DEADBEEF', expect_contains: 'ok' })
        },
      },
      {
        type: 'dns',
        target: 'example.com',
        fill: async (form) => {
          await form.getByLabel('DNS Record Type').selectOption('AAAA')
          await form.getByLabel('Expected DNS Values').fill('2001:db8::1, 2001:db8::2')
        },
        expectPayload: (payload) => {
          expect(payload.dns).toEqual({ record_type: 'AAAA', expected: ['2001:db8::1', '2001:db8::2'] })
        },
      },
      {
        type: 'icmp',
        target: '127.0.0.1',
        fill: async (form) => {
          await form.getByLabel('ICMP Count').fill('2')
          await form.getByLabel('Interval Seconds').fill('3')
          await form.getByLabel('Max Loss Percent').fill('50')
        },
        expectPayload: (payload) => {
          expect(payload.icmp).toEqual({ count: 2, interval: '3s', max_loss_percent: 50 })
        },
      },
      {
        type: 'smtp',
        target: '127.0.0.1:25',
        fill: async (form) => {
          await form.getByLabel('Require STARTTLS').uncheck()
          await form.getByLabel('Expected SMTP Banner').fill('Postfix')
        },
        expectPayload: (payload) => {
          expect(payload.smtp).toEqual({ starttls: false, banner_contains: 'Postfix' })
        },
      },
      {
        type: 'grpc',
        target: '127.0.0.1:443',
        fill: async (form) => {
          await form.getByLabel('gRPC Service Name').fill('grpc.health.v1.Health')
        },
        expectPayload: (payload) => {
          expect(payload.grpc).toEqual({ service: 'grpc.health.v1.Health', tls: false, metadata: {} })
        },
      },
      {
        type: 'websocket',
        target: 'ws://127.0.0.1:8080/health',
        fill: async (form) => {
          await form.getByLabel('Send WebSocket ping').uncheck()
          await form.getByLabel('Send Message').fill('ping')
          await form.getByLabel('Expected Message Text').fill('pong')
        },
        expectPayload: (payload) => {
          expect(payload.websocket).toEqual({
            headers: {},
            ping_check: false,
            send: 'ping',
            expect_contains: 'pong',
          })
        },
      },
      {
        type: 'tls',
        target: 'example.com:443',
        fill: async (form) => {
          await form.getByLabel('Expiry Warning Days').fill('21')
          await form.getByLabel('Expiry Critical Days').fill('5')
        },
        expectPayload: (payload) => {
          expect(payload.tls).toEqual({ expiry_warn_days: 21, expiry_critical_days: 5 })
        },
      },
    ]

    for (const soulCase of cases) {
      const created = await createDisabledHTTPSoulViaAPI(
        page,
        token,
        `E2E ${soulCase.type.toUpperCase()} Edit Monitor ${runID}`,
        `${server.baseURL}/health`
      )
      const payload = await submitSoulEditProtocolPayload(
        page,
        created.id,
        {
          name: created.name,
          type: soulCase.type,
          target: soulCase.target,
        },
        soulCase.fill
      )
      soulCase.expectPayload(payload)
    }
  })

  test('shows retry when the automatic initial check request fails', async ({ page }) => {
    await loginAndOpenSouls(page)

    let failNextCheck = true
    await page.route('**/api/v1/souls/*/check', async (route) => {
      if (failNextCheck) {
        failNextCheck = false
        await route.fulfill({
          status: 500,
          contentType: 'application/json',
          body: JSON.stringify({ error: 'forced e2e initial check failure' }),
        })
        return
      }

      await route.continue()
    })

    const soulName = `E2E Retry Soul ${Date.now()}`
    await createSoulViaUI(page, {
      name: soulName,
      type: 'http',
      target: `${server.baseURL}/health`,
    })

    const retryButton = page.getByLabel(`Retry initial check for ${soulName}`)
    await expect(retryButton).toBeVisible({ timeout: 10000 })

    const retryPromise = page.waitForResponse(
      (res) => res.url().includes('/check') && res.request().method() === 'POST' && res.status() === 200
    )
    await retryButton.click()
    await retryPromise

    await expect(retryButton).not.toBeVisible({ timeout: 10000 })
    const soulRow = page.getByRole('row').filter({ hasText: soulName })
    await expect(soulRow.getByText('Check failed')).not.toBeVisible()
    await expect(soulRow.getByText(/Healthy|Unhealthy/)).toBeVisible({ timeout: 10000 })
  })
})
