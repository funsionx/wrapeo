import { recordId } from '@/entities/catalog'

export type GrantTarget = { versionId: string; tokenId: string }
export type AccessGrant = GrantTarget & { agentName: string }
export type ProcedureAccess = {
  protected: boolean
  protectionEnabled?: boolean
  grants: AccessGrant[]
}
export type AccessError =
  | 'forbidden'
  | 'invalid'
  | 'missing'
  | 'conflict'
  | 'limited'
  | 'unavailable'
export type AccessResult<T> = { data: T } | { error: AccessError }

function object(value: unknown): Record<string, unknown> | null {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : null
}

export function protection(value: unknown) {
  const state = object(value)?.protected
  return typeof state === 'boolean' ? { protected: state } : null
}

export function accessMutation(method: string, value: unknown) {
  const body = object(value)
  if (!body) return null
  const keys = Object.keys(body)
  if (method === 'PUT' && keys.length === 1) return protection(body)
  if ((method !== 'PUT' && method !== 'DELETE') || keys.length !== 2)
    return null
  const versionId = recordId(body.versionId)
  const tokenId = recordId(body.tokenId)
  return versionId && tokenId
    ? { versionId: versionId.toLowerCase(), tokenId: tokenId.toLowerCase() }
    : null
}

export function parseProcedureAccess(value: unknown): ProcedureAccess | null {
  const body = object(value)
  const state = protection(body)
  if (!state || !Array.isArray(body?.grants)) return null
  const grants: AccessGrant[] = []
  for (const raw of body.grants) {
    const row = object(raw)
    const tokenId = recordId(row?.agent_token_id)
    const versionId = recordId(row?.version_id)
    if (!tokenId || !versionId || typeof row?.agent_name !== 'string')
      return null
    grants.push({ tokenId, versionId, agentName: row.agent_name })
  }
  const protectionEnabled = body.protection_enabled
  return {
    ...state,
    ...(typeof protectionEnabled === 'boolean' ? { protectionEnabled } : {}),
    grants,
  }
}
