import { test, expect, type Page } from '@playwright/test'

/**
 * What a session recording may hold of what a visitor types (#671), and which
 * addresses the client sends (#676).
 *
 * The page is a fixture the test serves itself from the environment's origin, so
 * the deployed /sdk.js runs for real in a real browser. The recording config and
 * the chunk endpoint are answered in the browser: nothing is stored on the
 * server and no real visitor is involved.
 *
 * The recorder is a second file (#679): the tests also check that it is asked
 * for only when a recording starts, and that its first frame is already masked.
 */

const FIXTURE_PATH = '/__sdk-recording-fixture'
const TYPED = ['SecretNameXyz', 'visitor@example.org', 'PrivateMessageQrs', 'EditableTextWvu']
// In the page before the recorder loads, so only the first snapshot holds them.
const PREFILLED = ['PrefilledValueLmn', 'PrefilledNoteOpq']

const FIELDS = `
  <input id="name" type="text" name="fullname">
  <input id="mail" type="email" name="mail">
  <input id="coupon" type="text" name="coupon">
  <textarea id="msg" name="msg"></textarea>
  <input type="text" name="prefilled" value="${PREFILLED[0]}">
  <textarea name="note">${PREFILLED[1]}</textarea>
  <div id="editable" contenteditable="true">start</div>`

async function serveFixture(page: Page, head = '') {
  const chunks: string[] = []
  const recorderRequests: string[] = []
  page.on('request', (request) => {
    if (request.url().includes('sdk-recorder.js')) recorderRequests.push(request.url())
  })
  const events: string[] = []
  let configFetches = 0
  await page.route(new RegExp(`${FIXTURE_PATH}`), (route) =>
    route.fulfill({ status: 200, contentType: 'text/html', body: `<html><body>${head}${FIELDS}</body></html>` }),
  )
  await page.route('**/api/v1/recording-config', (route) => {
    configFetches++
    return route.fulfill({ status: 200, contentType: 'application/json', body: '{"enabled":true,"sample_rate":1,"rules":[]}' })
  })
  await page.route('**/api/v1/recordings/chunk', (route) => {
    chunks.push(route.request().postData() ?? '')
    return route.fulfill({ status: 202, contentType: 'application/json', body: '{}' })
  })
  await page.route('**/api/v1/events', (route) => {
    events.push(route.request().postData() ?? '')
    return route.fulfill({ status: 202, contentType: 'application/json', body: '{}' })
  })
  return { chunks, events, recorderRequests, configFetches: () => configFetches }
}

async function typeIntoFields(page: Page) {
  await page.click('#name')
  await page.keyboard.type(TYPED[0])
  await page.click('#mail')
  await page.keyboard.type(TYPED[1])
  await page.click('#msg')
  await page.keyboard.type(TYPED[2])
  await page.click('#editable')
  await page.keyboard.type(TYPED[3])
  await page.click('#coupon')
  await page.keyboard.type('SAVE10')
}

test('a recording holds none of the typed values, except for a field the site names', async ({ page }) => {
  const seen = await serveFixture(page)
  await page.goto(FIXTURE_PATH)
  await page.addScriptTag({ url: '/sdk.js' })
  await page.evaluate(() => {
    const sdk = (window as unknown as { funnelbarn: { init: (o: object) => void } }).funnelbarn
    sdk.init({
      apiKey: 'e2e-not-a-key', endpoint: location.origin, flushInterval: 200,
      recording: true, recordingChunkMs: 300, recordUnmaskInputs: ['coupon'],
    })
  })
  await expect.poll(() => seen.chunks.length, { timeout: 10000 }).toBeGreaterThan(0)

  await typeIntoFields(page)
  const before = seen.chunks.length
  await expect.poll(() => seen.chunks.length, { timeout: 10000 }).toBeGreaterThan(before)

  const recorded = seen.chunks.join('\n')
  expect(seen.recorderRequests).toHaveLength(1)
  for (const value of [...TYPED, ...PREFILLED]) {
    expect(recorded.includes(value), `${value} must not appear in a recording chunk`).toBe(false)
  }
  expect(recorded.includes('"textContent":"start"'), 'contenteditable text must be masked').toBe(false)
  expect(recorded.includes('SAVE10'), 'a field the site names stays readable').toBe(true)
})

test('a page that rules recording out records nothing, whatever the server says', async ({ page }) => {
  const seen = await serveFixture(
    page,
    '<script src="/sdk.js" data-api-key="e2e-not-a-key" data-recording="true" data-no-recording></script>',
  )
  await page.goto(FIXTURE_PATH)
  await typeIntoFields(page)
  await page.waitForTimeout(2000)
  expect(seen.configFetches()).toBe(0)
  expect(seen.chunks).toHaveLength(0)
  expect(seen.recorderRequests).toHaveLength(0)
})

test('stripQuery sends no query string or fragment in any address, and keeps the utm values', async ({ page }) => {
  const seen = await serveFixture(page)
  await page.goto(`${FIXTURE_PATH}?q=SearchTextAbc&utm_source=newsletter#FragmentQrs`, {
    referer: 'https://ref.example/landing?token=RefTokenXyz',
  })
  await page.addScriptTag({ url: '/sdk.js' })
  await page.evaluate(async () => {
    const sdk = (window as unknown as { funnelbarn: { init: (o: object) => void; page: () => void; track: (n: string) => void } }).funnelbarn
    sdk.init({
      apiKey: 'e2e-not-a-key', endpoint: location.origin, flushInterval: 200,
      recording: true, recordingChunkMs: 300, stripQuery: true, tracePropagate: true,
    })
    sdk.page()
    sdk.track('after_search')
    // A linked request: its address is stored with the recording's traces.
    await fetch('/api/v1/health?token=TraceTokenQrs').catch(() => {})
    // A chunk is sent only when the page changed since the last one.
    document.body.append(document.createElement('hr'))
  })
  await expect.poll(() => seen.events.length, { timeout: 10000 }).toBeGreaterThan(0)
  await expect.poll(() => seen.chunks.some((c) => c.includes('"traces"')), { timeout: 10000 }).toBe(true)

  const sent = [...seen.events, ...seen.chunks].join('\n')
  for (const leak of ['SearchTextAbc', 'FragmentQrs', 'RefTokenXyz', 'TraceTokenQrs']) {
    expect(sent.includes(leak), `${leak} must not be sent`).toBe(false)
  }
  const pageView = seen.events.map((b) => JSON.parse(b)).find((b) => b.name === 'page_view')
  expect(pageView.url.endsWith(FIXTURE_PATH)).toBe(true)
  expect(pageView.referrer).toBe('https://ref.example/landing')
  expect(pageView.utm_source).toBe('newsletter')
})
