import { recordId } from '@/entities/catalog'
import { procedureSlug } from '@/entities/catalog/index.server'
import { currentUser, sameOrigin } from '@/features/admin-session/index.server'
import {
  type AccessError,
  accessMutation,
  archiveProcedure,
  setProcedureProtection,
  updateProcedureGrant,
} from '@/features/manage-procedure-access/index.server'
import { agentAdminConnection } from '@/shared/config/core.server'
import { readBoundedText } from '@/shared/lib/bounded-text.server'

const status: Record<AccessError, number> = {
  forbidden: 403,
  invalid: 422,
  missing: 404,
  conflict: 409,
  limited: 429,
  unavailable: 502,
}

function failed(error: AccessError, statusCode = status[error]) {
  return Response.json({ error }, { status: statusCode })
}

export async function mutateProcedureAccess(
  request: Request,
  procedureId: string,
) {
  const username = currentUser()
  if (!username || !sameOrigin()) return failed('forbidden')
  const connection = agentAdminConnection(username)
  if (!connection) return failed('forbidden')

  const id = recordId(procedureId)
  if (!id) return failed('missing')
  const method = request.method
  if (method !== 'PUT' && method !== 'DELETE') return failed('invalid')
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

  const input = accessMutation(method, body)
  if (!input) return failed('invalid')
  try {
    const slug = await procedureSlug(id)
    if (!slug) return failed('missing')
    if ('protected' in input) {
      const result = await setProcedureProtection(connection, slug, input)
      return 'error' in result
        ? failed(result.error)
        : Response.json(result.data)
    }
    const result = await updateProcedureGrant(connection, slug, method, input)
    return 'error' in result
      ? failed(result.error)
      : new Response(null, { status: 204 })
  } catch {
    return failed('unavailable')
  }
}

export async function deleteProcedure(procedureId: string) {
  const username = currentUser()
  if (!username || !sameOrigin()) return failed('forbidden')
  const connection = agentAdminConnection(username)
  if (!connection) return failed('forbidden')
  const id = recordId(procedureId)
  if (!id) return failed('missing')
  try {
    const slug = await procedureSlug(id)
    if (!slug) return failed('missing')
    const result = await archiveProcedure(connection, slug)
    return 'error' in result
      ? failed(result.error)
      : new Response(null, { status: 204 })
  } catch {
    return failed('unavailable')
  }
}
