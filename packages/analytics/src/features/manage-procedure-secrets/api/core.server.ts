import type { CoreConnection } from '@/shared/config/core.server'
import { readBoundedText } from '@/shared/lib/bounded-text.server'
import {
  type InvitationTarget,
  parseExchange,
  parseInvitation,
  parseProcedureSecrets,
  type SecretError,
  type SecretResult,
} from '../model/secrets'

const adminPrefix = '/v1/admin/'
const scopedPrefix = '/v1/secret-sessions'
const coreErrors: Record<number, SecretError> = {
  400: 'invalid',
  401: 'unauthorized',
  403: 'forbidden',
  404: 'missing',
  409: 'conflict',
  410: 'missing',
  422: 'invalid',
  429: 'limited',
}

async function call<T>(
  { origin, token }: { origin: string; token?: string },
  path: string,
  method: 'GET' | 'POST' | 'PUT' | 'DELETE',
  status: number,
  parse: (data: unknown) => T | null,
  input?: Record<string, string>,
): Promise<SecretResult<T>> {
  try {
    const response = await fetch(new URL(path, origin), {
      method,
      headers: {
        Accept: 'application/json',
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
        ...(input ? { 'Content-Type': 'application/json' } : {}),
      },
      body: input ? JSON.stringify(input) : undefined,
      redirect: 'error',
      signal: AbortSignal.timeout(8000),
    })
    if (response.status !== status) {
      void response.body?.cancel().catch(() => undefined)
      return { error: coreErrors[response.status] ?? 'unavailable' }
    }
    const raw = await readBoundedText(response.body, 1024 * 1024)
    const data = raw === null ? null : parse(raw ? JSON.parse(raw) : null)
    return data === null ? { error: 'unavailable' } : { data }
  } catch {
    return { error: 'unavailable' }
  }
}

function adminPath(slug: string) {
  return `${adminPrefix}procedures/${encodeURIComponent(slug)}/secrets`
}

function setupProcedurePath(slug: string) {
  return `${scopedPrefix}/procedures/${encodeURIComponent(slug)}`
}

export function readAdminSecrets(
  connection: CoreConnection,
  slug: string,
  versionId?: string,
) {
  const query = versionId ? `?version_id=${encodeURIComponent(versionId)}` : ''
  return call(
    connection,
    `${adminPath(slug)}${query}`,
    'GET',
    200,
    parseProcedureSecrets,
  )
}

export function approveSecrets(
  connection: CoreConnection,
  slug: string,
  version_id: string,
) {
  return call(
    connection,
    `${adminPath(slug)}/approve`,
    'POST',
    204,
    () => true,
    { version_id },
  )
}

export function inviteSecretSetup(
  connection: CoreConnection,
  agent_token_id: string,
  target: InvitationTarget,
) {
  return call(
    connection,
    `${adminPrefix}secret-invitations`,
    'POST',
    201,
    parseInvitation,
    { agent_token_id, ...target },
  )
}

export function exchangeSecretInvitation(origin: string, invitation: string) {
  return call(
    { origin },
    scopedPrefix,
    'POST',
    201,
    (data) => parseExchange(data, 'session'),
    { invitation },
  )
}

export function readOwnSecrets(
  connection: CoreConnection,
  slug: string,
  version?: string,
) {
  const query = version ? `?version_id=${encodeURIComponent(version)}` : ''
  return call(
    connection,
    `${setupProcedurePath(slug)}${query}`,
    'GET',
    200,
    (data) => {
      const result = parseProcedureSecrets(data)
      return result && (!version || result.version_id === version)
        ? result
        : null
    },
  )
}

export function updateOwnSecret(
  connection: CoreConnection,
  slug: string,
  name: string,
  versionId: string,
  value: string | null,
  allowInactive: boolean,
) {
  const query = new URLSearchParams({ version_id: versionId })
  if (allowInactive) query.set('allow_inactive', 'true')
  return call(
    connection,
    `${setupProcedurePath(slug)}/secrets/${encodeURIComponent(name)}?${query}`,
    value === null ? 'DELETE' : 'PUT',
    204,
    () => true,
    value === null ? undefined : { value },
  )
}
