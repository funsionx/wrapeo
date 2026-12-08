import { currentUser, sameOrigin } from '@/features/admin-session/index.server'
import {
  archiveRevokedAgentTokens,
  issueAgentToken,
  revokeAgentToken,
  type TokenError,
  tokenId,
  tokenIssue,
} from '@/features/manage-agent-tokens/index.server'
import { agentAdminConnection } from '@/shared/config/core.server'
import { readBoundedText } from '@/shared/lib/bounded-text.server'

const status: Record<TokenError, number> = {
  forbidden: 403,
  invalid: 422,
  missing: 404,
  limited: 429,
  unavailable: 502,
}

function failed(error: TokenError, statusCode = status[error]) {
  return Response.json(
    { error },
    { status: statusCode, headers: { 'Cache-Control': 'private, no-store' } },
  )
}

export async function mutateAgentTokens(
  request: Request,
  action: 'issue' | 'revoke' | 'clear-revoked',
) {
  const username = currentUser()
  if (!username || !sameOrigin()) return failed('forbidden')
  const connection = agentAdminConnection(username)
  if (!connection) return failed('forbidden')
  if (action === 'clear-revoked') {
    const result = await archiveRevokedAgentTokens(connection)
    return 'error' in result
      ? failed(result.error)
      : Response.json(result.data, {
          headers: { 'Cache-Control': 'private, no-store' },
        })
  }
  if (
    request.headers.get('Content-Type')?.split(';')[0].trim().toLowerCase() !==
    'application/json'
  ) {
    return failed('invalid', 415)
  }

  let body: unknown
  try {
    const text = await readBoundedText(request.body, 4096)
    if (text === null) return failed('invalid', 413)
    body = JSON.parse(text)
  } catch {
    return failed('invalid')
  }

  if (action === 'issue') {
    const input = tokenIssue(body)
    if (!input) return failed('invalid')
    const result = await issueAgentToken(connection, input)
    if ('error' in result) return failed(result.error)
    return Response.json(result.data, {
      status: 201,
      headers: { 'Cache-Control': 'private, no-store' },
    })
  }

  const id = tokenId(body)?.toLowerCase()
  if (!id) return failed('invalid')
  const result = await revokeAgentToken(connection, id)
  if ('error' in result) return failed(result.error)
  return Response.json(result.data, {
    headers: { 'Cache-Control': 'private, no-store' },
  })
}
