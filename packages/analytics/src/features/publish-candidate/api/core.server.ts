import { recordId } from '@/entities/catalog'
import { type CoreConnection, coreOrigin } from '@/shared/config/core.server'
import { requestCore } from '@/shared/lib/core-request.server'
import type { Candidate, PublicationError } from '../model/publication'

export function publisherConnection(username: string): CoreConnection | null {
  const publishers = (process.env.WRAPEO_ANALYTICS_PUBLISHERS ?? '')
    .split(',')
    .map((name) => name.trim())
  if (!username || !publishers.includes(username)) return null

  const token = process.env.WRAPEO_CANDIDATE_TOKEN
  const origin = coreOrigin(process.env.WRAPEO_ANALYTICS_CORE_URL)
  if (!token || /\s/.test(token) || !origin) return null
  return { origin, token }
}

export async function publishToCore(
  connection: CoreConnection,
  slug: string,
  parent: string,
  source: string,
): Promise<{ candidate: Candidate } | { error: PublicationError }> {
  const path = `/v1/procedures/${encodeURIComponent(slug)}/versions/${encodeURIComponent(parent)}/candidate`
  const result = await requestCore(connection, path, {
    method: 'POST',
    status: [200, 201],
    maxBytes: 4096,
    errors: {
      400: 'invalid_source',
      404: 'missing_parent',
      409: 'conflict',
      422: 'invalid_source',
    } as const,
    body: { source },
    parse(value) {
      if (value === null || typeof value !== 'object') return null
      const record = value as Record<string, unknown>
      const id = recordId(record.version_id)
      const digest = record.content_digest
      return id &&
        id.toLowerCase() !== parent.toLowerCase() &&
        typeof digest === 'string' &&
        /^[a-f0-9]{64}$/.test(digest)
        ? { version_id: id, content_digest: digest }
        : null
    },
  })
  return 'error' in result ? result : { candidate: result.data }
}
