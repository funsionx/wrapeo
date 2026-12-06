import type { CoreConnection } from '@/shared/config/core.server'
import { readBoundedText } from '@/shared/lib/bounded-text.server'
import {
  type AccessResult,
  type GrantTarget,
  parseProcedureAccess,
  protection,
} from '../model/access'

function pathFor(slug: string) {
  return `/v1/auth/procedures/${encodeURIComponent(slug)}/access`
}

async function call<T>(
  { origin, token }: CoreConnection,
  path: string,
  method: 'GET' | 'PUT' | 'DELETE',
  parse?: (data: unknown) => T | null,
  body?: string,
): Promise<AccessResult<T | null>> {
  try {
    const response = await fetch(new URL(path, origin), {
      method,
      headers: {
        Authorization: `Bearer ${token}`,
        Accept: 'application/json',
        ...(body ? { 'Content-Type': 'application/json' } : {}),
      },
      body,
      redirect: 'error',
      signal: AbortSignal.timeout(8000),
    })
    if (response.status !== (parse ? 200 : 204)) {
      void response.body?.cancel().catch(() => undefined)
      if (response.status === 404) return { error: 'missing' }
      if (response.status === 409) return { error: 'conflict' }
      if (response.status === 429) return { error: 'limited' }
      if (response.status === 400 || response.status === 422)
        return { error: 'invalid' }
      return { error: 'unavailable' }
    }

    if (!parse) return { data: null }
    const text = await readBoundedText(response.body, 1024 * 1024)
    const data = text && parse(JSON.parse(text))
    return data ? { data } : { error: 'unavailable' }
  } catch {
    return { error: 'unavailable' }
  }
}

export function readProcedureAccess(connection: CoreConnection, slug: string) {
  return call(connection, pathFor(slug), 'GET', parseProcedureAccess)
}

export function setProcedureProtection(
  connection: CoreConnection,
  slug: string,
  enabled: boolean,
) {
  return call(
    connection,
    pathFor(slug),
    'PUT',
    protection,
    JSON.stringify({ protected: enabled }),
  )
}

export function updateProcedureGrant(
  connection: CoreConnection,
  slug: string,
  method: 'PUT' | 'DELETE',
  { versionId, tokenId }: GrantTarget,
) {
  return call(connection, `${pathFor(slug)}/${versionId}/${tokenId}`, method)
}
