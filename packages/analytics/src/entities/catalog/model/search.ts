import type { SearchSchemaInput } from '@tanstack/react-router'

type PageInput = { page?: number }
type ProcedureInput = PageInput & { q?: string }
type RunInput = ProcedureInput & {
  status?: RunStatus | ''
  from?: string
  to?: string
  version?: string
}

export const runStatuses = [
  'queued',
  'running',
  'succeeded',
  'failed',
  'unknown',
] as const
export type RunStatus = (typeof runStatuses)[number]
export const pageSize = 25
export const maxPage = 1000

export function normalizePage(search: Record<string, unknown> = {}) {
  const raw: unknown = search?.page
  const page =
    typeof raw === 'string' && /^\d{1,4}$/.test(raw) ? Number(raw) : raw
  return {
    page:
      typeof page === 'number' &&
      Number.isSafeInteger(page) &&
      page > 0 &&
      page <= maxPage
        ? page
        : 1,
  }
}

// biome-ignore lint/suspicious/noControlCharactersInRegex: Remove control characters before sending slugs to Postgres.
const controlCharacters = /[\u0000-\u001f\u007f-\u009f]/g

export function normalizeProcedureSearch(search: Record<string, unknown>) {
  return {
    ...normalizePage(search),
    q:
      typeof search?.q === 'string'
        ? search.q.replace(controlCharacters, '').trim().slice(0, 100)
        : '',
  }
}

function dateFilter(value: unknown) {
  if (typeof value !== 'string' || !/^[1-9]\d{3}-\d{2}-\d{2}$/.test(value))
    return ''
  const date = new Date(`${value}T00:00:00Z`)
  return Number.isFinite(date.getTime()) &&
    date.toISOString().slice(0, 10) === value
    ? value
    : ''
}

export function normalizeRunSearch(search: Record<string, unknown>) {
  const status: RunStatus | '' =
    runStatuses.find((status) => status === search?.status) ?? ''
  return {
    ...normalizeProcedureSearch(search),
    status,
    from: dateFilter(search?.from),
    to: dateFilter(search?.to),
    version: recordId(search?.version) ?? '',
  }
}

const uuidPattern =
  /^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/i
export function recordId(id: unknown) {
  return typeof id === 'string' && uuidPattern.test(id) ? id : null
}

export function pageSearch(search: PageInput & SearchSchemaInput) {
  return normalizePage(search)
}

export function procedureSearch(search: ProcedureInput & SearchSchemaInput) {
  return normalizeProcedureSearch(search)
}

export function runSearch(search: RunInput & SearchSchemaInput) {
  return normalizeRunSearch(search)
}
