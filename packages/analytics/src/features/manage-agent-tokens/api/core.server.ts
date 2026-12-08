import type { CoreConnection } from '@/shared/config/core.server'
import { requestCore } from '@/shared/lib/core-request.server'
import {
  clearedTokens,
  issuedToken,
  revokedToken,
  type TokenIssue,
  tokenPage,
} from '../model/token'

const tokenPath = '/v1/auth/agent-tokens'
const fetchOptions = {
  errors: { 400: 'invalid', 404: 'missing', 422: 'invalid', 429: 'limited' },
  maxBytes: 64 * 1024,
} as const

export function listAgentTokens(connection: CoreConnection, cursor: string) {
  const query = cursor ? `?cursor=${encodeURIComponent(cursor)}` : ''
  return requestCore(connection, `${tokenPath}${query}`, {
    ...fetchOptions,
    method: 'GET',
    status: 200,
    parse: tokenPage,
  })
}

export function issueAgentToken(connection: CoreConnection, body: TokenIssue) {
  return requestCore(connection, tokenPath, {
    ...fetchOptions,
    method: 'POST',
    status: 201,
    body,
    parse: issuedToken,
  })
}

export function revokeAgentToken(connection: CoreConnection, id: string) {
  return requestCore(connection, `${tokenPath}/${encodeURIComponent(id)}`, {
    ...fetchOptions,
    method: 'DELETE',
    status: 200,
    parse: (data) => {
      const receipt = revokedToken(data)
      return receipt?.id === id ? receipt : null
    },
  })
}

export function archiveRevokedAgentTokens(connection: CoreConnection) {
  return requestCore(connection, `${tokenPath}/revoked`, {
    ...fetchOptions,
    method: 'DELETE',
    status: 200,
    parse: clearedTokens,
  })
}
