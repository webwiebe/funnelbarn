// Page insights (specs/014). Mirrors internal/features/pages.
import { request } from './api'
import type { Recording } from './api-types'
import { withQuery } from './query'

export interface PageCounts {
  views: number
  visits: number
  returning_visits: number
  entries: number
  exits: number
  engaged: number
  /** Sessions that saw only this page and did not engage with it. */
  bounces: number
  /** Fractions; null when there is nothing to divide by. */
  engagement_rate: number | null
  exit_rate: number | null
  bounce_rate: number | null
}

export interface PageRow extends PageCounts {
  page: string
}

export interface PageListing {
  pages: PageRow[]
  total: number
  totals: PageCounts
  limit: number
  offset: number
}

export interface PageListParams {
  range: string
  environment: string
  device: string
  q: string
  sort: string
  order: string
  limit: number
  offset: number
}

export const listPages = (projectId: string, params: PageListParams) =>
  request<PageListing>(withQuery(`/api/v1/projects/${projectId}/pages`, { ...params }))

export interface Timing {
  ttfb_ms: number | null
  fcp_ms: number | null
  lcp_ms: number | null
  /** Views that reported any of the three. */
  samples: number
}

export interface DayCounts extends PageCounts {
  day: string
}

export interface ValueCounts extends PageCounts {
  value: string
}

/** What visitors did on the views that reported it. */
export interface PageActivityData {
  samples: number
  /** The middle value. */
  visible_ms: number | null
  clicks_per_view: number | null
  scroll_samples: number
  /** Views that saw at least 25, 50, 75 and 100 percent of the page. */
  scroll_reach: number[]
}

export interface ActionCount {
  value: string
  count: number
  views: number
}

export interface PageDetailData {
  page: string
  totals: PageCounts
  timing: Timing
  activity: PageActivityData
  actions: Record<'click_out' | 'form_start' | 'form_submit', ActionCount[]>
  series: DayCounts[]
  breakdowns: Record<string, ValueCounts[]>
}

/** How a filter asks for the views that have no value. */
export const NO_VALUE = '(none)'

export interface PageDetailParams {
  page: string
  range: string
  environment: string
  filters: Record<string, string>
}

export const getPageDetail = (projectId: string, { filters, ...params }: PageDetailParams) =>
  request<PageDetailData>(withQuery(`/api/v1/projects/${projectId}/pages/detail`, { ...params, ...filters }))

export interface PageOverviewData {
  series: DayCounts[]
  busiest: PageRow[]
  bouncing: PageRow[]
  unengaging: PageRow[]
}

export interface PageOverviewParams {
  range: string
  environment: string
  device: string
  q: string
}

export const getPageOverview = (projectId: string, params: PageOverviewParams) =>
  request<PageOverviewData>(withQuery(`/api/v1/projects/${projectId}/pages/overview`, { ...params }))

export interface PageRecordingsData {
  recordings: Recording[]
  total: number
  limit: number
  offset: number
}

export interface PageRecordingsParams extends PageDetailParams {
  limit: number
  offset: number
}

export const getPageRecordings = (projectId: string, { filters, ...params }: PageRecordingsParams) =>
  request<PageRecordingsData>(withQuery(`/api/v1/projects/${projectId}/pages/recordings`, { ...params, ...filters }))

/** One visitor: a signed-in user, or one address on one browser and device. */
export interface VisitorRow {
  /** The latest visit; names the visitor without putting an address in a URL. */
  session_id: string
  ip: string
  country: string
  device: string
  browser: string
  os: string
  connection: string
  identified: boolean
  visits: number
  views: number
  pages: number
  engaged: number
  first_seen: string
  last_seen: string
}

export interface VisitorsData {
  visitors: VisitorRow[]
  total: number
  /** How many of them visited more than once. */
  repeat: number
  limit: number
  offset: number
}

export interface VisitorsParams extends PageDetailParams {
  repeat: string
  sort: string
  order: string
  limit: number
  offset: number
}

export const getPageVisitors = (projectId: string, { filters, ...params }: VisitorsParams) =>
  request<VisitorsData>(withQuery(`/api/v1/projects/${projectId}/pages/visitors`, { ...params, ...filters }))

export interface Step {
  name: string
  page: string
  at: string
  properties?: unknown
}

export interface Visit {
  session_id: string
  started: string
  source: string
  campaign: string
  views: number
  recordings: Recording[]
  steps: Step[]
}

export interface VisitorData extends VisitorRow {
  sessions: Visit[]
  /** The visits shown have more events than are listed. */
  truncated: boolean
  limit: number
  offset: number
}

export interface VisitorParams {
  session: string
  environment: string
  limit: number
  offset: number
}

export const getVisitor = (projectId: string, params: VisitorParams) =>
  request<VisitorData>(withQuery(`/api/v1/projects/${projectId}/pages/visitor`, { ...params }))
