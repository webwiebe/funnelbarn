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

export interface PageDetailData {
  page: string
  totals: PageCounts
  timing: Timing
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
