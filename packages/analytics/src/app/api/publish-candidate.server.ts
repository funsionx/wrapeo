import { recordId } from '@/entities/catalog'
import { versionSlug } from '@/entities/catalog/index.server'
import { currentUser, sameOrigin } from '@/features/admin-session/index.server'
import {
  maxSourceBytes,
  type PublicationError,
  publisherConnection,
  publishToCore,
} from '@/features/publish-candidate/index.server'
import { readBoundedText } from '@/shared/lib/bounded-text.server'

const statuses: Record<PublicationError, number> = {
  forbidden: 403,
  too_large: 413,
  invalid_source: 422,
  missing_parent: 404,
  conflict: 409,
  unavailable: 502,
}

function failed(error: PublicationError) {
  return Response.json({ error }, { status: statuses[error] })
}

export async function publishCandidate(request: Request, versionId: string) {
  const username = currentUser()
  if (!username || !sameOrigin()) return failed('forbidden')
  const connection = publisherConnection(username)
  if (!connection) return failed('forbidden')

  const parent = recordId(versionId)
  if (!parent) return failed('missing_parent')
  if (
    request.headers.get('Content-Type')?.split(';')[0].trim().toLowerCase() !==
    'text/plain'
  ) {
    return failed('invalid_source')
  }

  let source: string | null
  try {
    source = await readBoundedText(request.body, maxSourceBytes)
  } catch {
    return failed('invalid_source')
  }
  if (source === null) return failed('too_large')
  if (!source || source.includes('\0')) return failed('invalid_source')

  try {
    const slug = await versionSlug(parent)
    if (!slug) return failed('missing_parent')
    const result = await publishToCore(connection, slug, parent, source)
    return 'error' in result
      ? failed(result.error)
      : Response.json(result.candidate, { status: 201 })
  } catch {
    return failed('unavailable')
  }
}
