// The breakdowns of a page, in the order the screen shows them. Keys mirror
// internal/features/pages.
export interface Dimension {
  key: string
  title: string
  /** What a view without a value is called. */
  empty: string
  /** The value is a page of the same site. */
  isPage?: boolean
  format?: (value: string) => string
}

function countryName(code: string): string {
  try {
    return new Intl.DisplayNames(['en'], { type: 'region' }).of(code) ?? code
  } catch {
    return code
  }
}

const capitalise = (value: string) => value.charAt(0).toUpperCase() + value.slice(1)

export const DIMENSIONS: Dimension[] = [
  { key: 'source', title: 'Sources', empty: 'Direct or unknown' },
  { key: 'campaign', title: 'Campaigns', empty: 'No campaign' },
  { key: 'medium', title: 'Mediums', empty: 'No medium' },
  { key: 'prev', title: 'Came from', empty: 'Landed here', isPage: true },
  { key: 'next', title: 'Went next', empty: 'Left the site', isPage: true },
  { key: 'device', title: 'Devices', empty: 'Unknown', format: capitalise },
  { key: 'browser', title: 'Browsers', empty: 'Unknown' },
  { key: 'os', title: 'Operating systems', empty: 'Unknown' },
  { key: 'country', title: 'Countries', empty: 'Unknown', format: countryName },
  { key: 'connection', title: 'Network', empty: 'Unknown', format: capitalise },
  { key: 'scheme', title: 'Light or dark', empty: 'Unknown', format: capitalise },
]

export function valueLabel(dimension: Dimension, value: string): string {
  if (value === '') return dimension.empty
  return dimension.format ? dimension.format(value) : value
}
