// Page insights (specs/014). Mirrors internal/features/pages.
import { request } from './api'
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
