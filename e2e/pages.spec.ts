/**
 * The per-page screens against a project with three known sessions.
 *
 * The test creates its own project, sends the events through the public ingest
 * endpoint, waits for the writer to index them, reads the screens and deletes
 * the project.
 *
 * E2E_SCREENSHOT_DIR, when set, saves a picture of each screen there.
 */
import { randomBytes } from 'node:crypto'
import { test, expect, type Page } from '@playwright/test'

// DetectBot marks a HeadlessChrome User-Agent as a bot, and bots are left out
// of the page numbers.
const DESKTOP =
  'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36'
const PHONE =
  'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1'

const HOST = 'pages-e2e.invalid'

async function shot(page: Page, name: string) {
  const dir = process.env.E2E_SCREENSHOT_DIR
  if (!dir) return
  // The charts draw themselves in over 1.5 seconds.
  await page.waitForTimeout(2000)
  await page.screenshot({ path: `${dir}/${name}.png`, fullPage: true })
}

async function signIn(page: Page) {
  const login = await page.request.post('/api/v1/login', {
    data: { username: process.env.E2E_USERNAME, password: process.env.E2E_PASSWORD },
  })
  expect(login.ok(), `Login failed: ${login.status()}`).toBeTruthy()
  const csrf = login
    .headersArray()
    .filter((h) => h.name.toLowerCase() === 'set-cookie')
    .map((h) => h.value.match(/funnelbarn_csrf=([^;]+)/))
    .find(Boolean)
  expect(csrf, 'login did not set funnelbarn_csrf cookie').toBeTruthy()
  return { 'X-FunnelBarn-CSRF': decodeURIComponent(csrf![1]) }
}

/**
 * A desktop visitor reads the home page, goes on to pricing, scrolls down and
 * clicks a link to another site, then comes back to pricing later. A phone
 * visitor lands on pricing and leaves.
 */
async function sendSessions(page: Page, key: string) {
  const first = randomBytes(16).toString('hex')
  const phone = randomBytes(16).toString('hex')
  const again = randomBytes(16).toString('hex')
  const events = [
    { session: first, ua: DESKTOP, minutesAgo: 10, name: 'page_view', path: '/', referrer: 'https://news.example/item' },
    { session: first, ua: DESKTOP, minutesAgo: 9, name: 'page_engaged', path: '/' },
    { session: first, ua: DESKTOP, minutesAgo: 8, name: 'page_view', path: '/pricing' },
    {
      session: first, ua: DESKTOP, minutesAgo: 7.5, name: 'web_vitals', path: '/pricing',
      properties: { scroll_depth: 80, visible_ms: 4000, clicks: 2 },
    },
    {
      session: first, ua: DESKTOP, minutesAgo: 7, name: 'click_out', path: '/pricing',
      properties: { destination: 'https://other.test/x' },
    },
    { session: phone, ua: PHONE, minutesAgo: 6, name: 'page_view', path: '/pricing' },
    { session: again, ua: DESKTOP, minutesAgo: 3, name: 'page_view', path: '/pricing' },
  ]
  for (const e of events) {
    const sent = await page.request.post('/api/v1/events', {
      headers: { 'x-funnelbarn-api-key': key, 'User-Agent': e.ua },
      data: {
        name: e.name,
        url: `https://${HOST}${e.path}`,
        referrer: e.referrer ?? '',
        properties: e.properties ?? {},
        session_id: e.session,
        environment: 'production',
        timestamp: new Date(Date.now() - e.minutesAgo * 60_000).toISOString(),
      },
    })
    expect(sent.status(), `ingest: ${await sent.text()}`).toBe(202)
  }
}

test('the page list, a page and its visitors show what was sent', async ({ page }) => {
  test.setTimeout(150_000)
  const headers = await signIn(page)
  const created = await page.request.post('/api/v1/projects', {
    headers,
    data: { name: 'E2E pages', slug: `e2e-pages-${randomBytes(6).toString('hex')}` },
  })
  expect(created.status()).toBe(201)
  const project = await created.json()
  const projectId: string = project.ID ?? project.id

  try {
    const keyResp = await page.request.post('/api/v1/apikeys', {
      headers,
      data: { project_id: projectId, name: 'e2e-pages' },
    })
    expect(keyResp.status()).toBe(201)
    await sendSessions(page, (await keyResp.json()).key)

    // The writer indexes on a 15 second cycle. The events come in through two
    // reader pods, so the engagement can be indexed after the views.
    await expect
      .poll(async () => {
        const body = await (await page.request.get(`/api/v1/projects/${projectId}/pages`)).json()
        const home = body.pages?.find((p: { page: string }) => p.page === `${HOST}/`)
        return [body.totals?.views ?? 0, home?.engaged ?? 0]
      }, { timeout: 90_000, intervals: [2000] })
      .toEqual([4, 1])

    const list = await (await page.request.get(`/api/v1/projects/${projectId}/pages`)).json()
    const row = (path: string) => list.pages.find((p: { page: string }) => p.page === `${HOST}${path}`)
    expect(list.total).toBe(2)
    expect(row('/')).toMatchObject({ views: 1, entries: 1, engaged: 1, bounces: 0, exits: 0 })
    expect(row('/pricing')).toMatchObject({ views: 3, visits: 3, entries: 2, exits: 3, bounces: 2, returning_visits: 1 })

    const detail = async () => {
      const url = `/api/v1/projects/${projectId}/pages/detail?page=${encodeURIComponent(`${HOST}/pricing`)}`
      return (await page.request.get(url)).json()
    }
    await expect
      .poll(async () => {
        const body = await detail()
        return [body.activity?.samples ?? 0, body.actions?.click_out?.length ?? 0]
      }, { timeout: 60_000, intervals: [2000] })
      .toEqual([1, 1])
    expect(await detail()).toMatchObject({
      activity: { visible_ms: 4000, clicks_per_view: 2, scroll_reach: [1, 1, 1, 0] },
      actions: { click_out: [{ value: 'https://other.test/x', count: 1, views: 1 }] },
    })

    await page.goto(`/pages/${projectId}`)
    const pages = page.getByRole('table', { name: 'Pages' })
    await expect(pages.getByRole('link', { name: '/pricing', exact: true })).toBeVisible({ timeout: 15000 })
    await expect(pages.getByRole('row')).toHaveCount(3)
    await shot(page, 'pages-list')

    await pages.getByRole('link', { name: '/pricing', exact: true }).click()
    await expect(page.getByRole('heading', { level: 1, name: '/pricing' })).toBeVisible()
    const visitors = page.getByRole('region', { name: 'Visitors' })
    await expect(visitors.getByText('1 came more than once.')).toBeVisible({ timeout: 15000 })
    await expect(visitors.getByRole('row')).toHaveCount(3)
    await expect(page.getByRole('region', { name: 'Clicked out to' })).toContainText('https://other.test/x')
    await expect(page.getByRole('region', { name: 'Scroll depth' })).toBeVisible()
    await shot(page, 'page-detail')

    await visitors.getByRole('link').first().click()
    await expect(page).toHaveURL(/\/visitor\?session=/)
    await expect(page.getByText('/pricing').first()).toBeVisible({ timeout: 15000 })
    await shot(page, 'visitor')

    await page.goto(`/pages/${projectId}/visitors`)
    await expect(page.getByRole('region', { name: 'Visitors' }).getByRole('row')).toHaveCount(3)
    await shot(page, 'visitors')

    await page.setViewportSize({ width: 390, height: 844 })
    await page.goto(`/pages/${projectId}`)
    await expect(page.getByRole('table', { name: 'Pages' })).toBeVisible()
    await shot(page, 'pages-list-phone')
    await page.goto(`/pages/${projectId}/view?page=${encodeURIComponent(`${HOST}/pricing`)}`)
    await expect(page.getByRole('heading', { level: 1, name: '/pricing' })).toBeVisible()
    await expect(page.getByRole('region', { name: 'Visitors' }).getByRole('row')).toHaveCount(3)
    await shot(page, 'page-detail-phone')
  } finally {
    await page.request.delete(`/api/v1/projects/${projectId}`, { headers })
  }
})
