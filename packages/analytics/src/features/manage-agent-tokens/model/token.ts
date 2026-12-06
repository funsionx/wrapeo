import { recordId } from '@/entities/catalog'

export const agentScopes = [
  'catalog:read',
  'runs:execute',
  'versions:publish',
  'versions:activate',
] as const

export type AgentScope = (typeof agentScopes)[number]
export type AgentToken = {
  id: string
  name: string
  scopes: AgentScope[]
  created_at: string
  expires_at: string
  revoked_at?: string
}

export type AgentTokenPage = { tokens: AgentToken[]; next_cursor?: string }
export type IssuedAgentToken = { credential: AgentToken; token: string }
export type RevokedAgentToken = { id: string; revoked_at: string }

export const maxTokenNameLength = 80
export const maxTokenTtl = 90

export type TokenIssue = {
  name: string
  scopes: AgentScope[]
  ttl_days: number
}
export type TokenError =
  | 'forbidden'
  | 'invalid'
  | 'missing'
  | 'limited'
  | 'unavailable'

function object(value: unknown): Record<string, unknown> | null {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : null
}

function scopes(value: unknown): AgentScope[] | null {
  return Array.isArray(value) &&
    value.length > 0 &&
    value.length <= agentScopes.length &&
    value.every((scope) => agentScopes.includes(scope)) &&
    new Set(value).size === value.length
    ? value
    : null
}

export function tokenIssue(input: unknown): TokenIssue | null {
  const body = object(input)
  if (!body) return null
  const { name, scopes: requestedScopes, ttl_days: ttl } = body
  const trimmed = typeof name === 'string' ? name.trim() : ''
  const selected = scopes(requestedScopes)
  return trimmed &&
    Array.from(trimmed).length <= maxTokenNameLength &&
    !/\p{Cc}/u.test(trimmed) &&
    selected &&
    typeof ttl === 'number' &&
    Number.isInteger(ttl) &&
    ttl >= 1 &&
    ttl <= maxTokenTtl
    ? { name: trimmed, scopes: selected, ttl_days: ttl }
    : null
}

export function tokenId(input: unknown) {
  return recordId(object(input)?.id)
}

function timestamp(value: unknown) {
  return typeof value === 'string' && Number.isFinite(Date.parse(value))
    ? value
    : null
}

function agentToken(input: unknown): AgentToken | null {
  const row = object(input)
  if (!row) return null
  const id = tokenId(row)
  const selected = scopes(row.scopes)
  const created_at = timestamp(row.created_at)
  const expires_at = timestamp(row.expires_at)
  const revoked_at = timestamp(row.revoked_at)
  if (
    !id ||
    typeof row.name !== 'string' ||
    !selected ||
    !created_at ||
    !expires_at ||
    (row.revoked_at != null && !revoked_at)
  )
    return null

  return {
    id,
    name: row.name,
    scopes: selected,
    created_at,
    expires_at,
    ...(revoked_at ? { revoked_at } : {}),
  }
}

export function tokenPage(input: unknown): AgentTokenPage | null {
  const body = object(input)
  if (!Array.isArray(body?.tokens) || body.tokens.length > 50) return null
  const tokens: AgentToken[] = []
  for (const value of body.tokens) {
    const token = agentToken(value)
    if (!token) return null
    tokens.push(token)
  }
  const cursor = recordId(body.next_cursor)
  if (body.next_cursor !== undefined && !cursor) return null
  return { tokens, ...(cursor ? { next_cursor: cursor } : {}) }
}

export function issuedToken(input: unknown): IssuedAgentToken | null {
  const body = object(input)
  const credential = agentToken(body?.credential)
  const token = body?.token
  return credential &&
    typeof token === 'string' &&
    /^wea_[A-Za-z0-9_-]{42}[AEIMQUYcgkosw048]$/.test(token)
    ? { credential, token }
    : null
}

export function revokedToken(input: unknown): RevokedAgentToken | null {
  const body = object(input)
  const id = tokenId(body)
  const revoked_at = timestamp(body?.revoked_at)
  return id && revoked_at ? { id, revoked_at } : null
}

export function clearedTokens(value: unknown) {
  const removed = object(value)?.removed
  return typeof removed === 'number' &&
    Number.isSafeInteger(removed) &&
    removed >= 0
    ? { removed }
    : null
}
