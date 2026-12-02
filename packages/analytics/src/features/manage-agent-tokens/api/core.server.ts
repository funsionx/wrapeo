import type { CoreConnection } from '@/shared/config/core.server'
import { readBoundedText } from '@/shared/lib/bounded-text.server'
import {
  issuedToken,
  revokedToken,
  type TokenError,
  type TokenIssue,
  tokenPage,
} from '../model/token'

const tokenPath = '/v1/auth/agent-tokens'
const maxResponseBytes = 64 * 1024

type Result<T> = { data: T } | { error: TokenError }

async function callCore<T>(
  { origin, token }: CoreConnection,
  path: string,
  method: 'GET' | 'POST' | 'DELETE',
  expectedStatus: number,
  parse: (data: unknown) => T | null,
  body?: TokenIssue,
): Promise<Result<T>> {
  try {
    const response = await fetch(new URL(path, origin), {
      method,
      headers: {
        Authorization: `Bearer ${token}`,
        Accept: 'application/json',
        ...(body ? { 'Content-Type': 'application/json' } : {}),
      },
      body: body && JSON.stringify(body),
      redirect: 'error',
      signal: AbortSignal.timeout(8000),
    })
    if (response.status !== expectedStatus) {
      void response.body?.cancel().catch(() => undefined)
      if (response.status === 400 || response.status === 422)
        return { error: 'invalid' }
      if (response.status === 404) return { error: 'missing' }
      if (response.status === 429) return { error: 'limited' }
      return { error: 'unavailable' }
    }

    const text = await readBoundedText(response.body, maxResponseBytes)
    const result = text && parse(JSON.parse(text))
    return result ? { data: result } : { error: 'unavailable' }
  } catch {
    return { error: 'unavailable' }
  }
}

export function listAgentTokens(connection: CoreConnection, cursor: string) {
  const query = cursor ? `?cursor=${encodeURIComponent(cursor)}` : ''
  return callCore(connection, `${tokenPath}${query}`, 'GET', 200, tokenPage)
}

export function issueAgentToken(connection: CoreConnection, body: TokenIssue) {
  return callCore(connection, tokenPath, 'POST', 201, issuedToken, body)
}

export function revokeAgentToken(connection: CoreConnection, id: string) {
  return callCore(
    connection,
    `${tokenPath}/${encodeURIComponent(id)}`,
    'DELETE',
    200,
    (data) => {
      const receipt = revokedToken(data)
      return receipt?.id === id ? receipt : null
    },
  )
}
