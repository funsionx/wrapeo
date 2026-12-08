import type { CoreConnection } from '@/shared/config/core.server'
import { requestCore } from '@/shared/lib/core-request.server'
import {
  type GrantTarget,
  type ProtectionMutation,
  parseProcedureAccess,
  protection,
} from '../model/access'

const errors = {
  400: 'invalid',
  404: 'missing',
  409: 'conflict',
  422: 'invalid',
  429: 'limited',
} as const

function pathFor(slug: string) {
  return `/v1/auth/procedures/${encodeURIComponent(slug)}/access`
}

export function readProcedureAccess(
  connection: CoreConnection,
  slug: string,
  cursor?: string,
) {
  const query = cursor ? `?cursor=${encodeURIComponent(cursor)}` : ''
  return requestCore(connection, `${pathFor(slug)}${query}`, {
    method: 'GET',
    status: 200,
    errors,
    parse: parseProcedureAccess,
  })
}

export function setProcedureProtection(
  connection: CoreConnection,
  slug: string,
  body: ProtectionMutation,
) {
  return requestCore(connection, pathFor(slug), {
    method: 'PUT',
    status: 200,
    errors,
    body,
    parse: protection,
  })
}

export function updateProcedureGrant(
  connection: CoreConnection,
  slug: string,
  method: 'PUT' | 'DELETE',
  { versionId, tokenId }: GrantTarget,
) {
  return requestCore(connection, `${pathFor(slug)}/${versionId}/${tokenId}`, {
    method,
    status: 204,
    errors,
    parse: () => true,
  })
}

export function archiveProcedure(connection: CoreConnection, slug: string) {
  return requestCore(
    connection,
    `/v1/admin/procedures/${encodeURIComponent(slug)}`,
    {
      method: 'DELETE',
      status: 204,
      errors: { ...errors, 403: 'forbidden' } as const,
      parse: () => true,
    },
  )
}
