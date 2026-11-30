import { recordId } from '@/entities/catalog'
import { readBoundedText } from '@/shared/lib/bounded-text.server'
import type { Candidate, PublicationError } from '../model/publication'

type CoreConnection = { origin: string; token: string }

export function publisherConnection(username: string): CoreConnection | null {
  const publishers = (process.env.WRAPEO_ANALYTICS_PUBLISHERS ?? '')
    .split(',')
    .map((name) => name.trim())
  if (!username || !publishers.includes(username)) return null

  const token = process.env.WRAPEO_CANDIDATE_TOKEN
  const address = process.env.WRAPEO_ANALYTICS_CORE_URL
  if (!token || /\s/.test(token) || !address) return null
  try {
    const url = new URL(address)
    if (
      !['http:', 'https:'].includes(url.protocol) ||
      url.username ||
      url.password ||
      url.search ||
      url.hash ||
      url.pathname !== '/'
    )
      return null
    return { origin: url.origin, token }
  } catch {
    return null
  }
}

export async function publishToCore(
  connection: CoreConnection,
  slug: string,
  parent: string,
  source: string,
): Promise<{ candidate: Candidate } | { error: PublicationError }> {
  try {
    const path = `/v1/procedures/${encodeURIComponent(slug)}/versions/${encodeURIComponent(parent)}/candidate`
    const response = await fetch(new URL(path, connection.origin), {
      method: 'POST',
      headers: {
        Authorization: `Bearer ${connection.token}`,
        'Content-Type': 'application/json',
        Accept: 'application/json',
      },
      body: JSON.stringify({ source }),
      redirect: 'error',
      signal: AbortSignal.timeout(8000),
    })
    if (response.status !== 200 && response.status !== 201) {
      void response.body?.cancel().catch(() => undefined)
      if (response.status === 400 || response.status === 422)
        return { error: 'invalid_source' }
      if (response.status === 404) return { error: 'missing_parent' }
      if (response.status === 409) return { error: 'conflict' }
      return { error: 'unavailable' }
    }

    const text = await readBoundedText(response.body, 4096)
    const result = text ? JSON.parse(text) : null
    const id = recordId(result?.version_id)
    if (
      !id ||
      id.toLowerCase() === parent.toLowerCase() ||
      typeof result?.content_digest !== 'string' ||
      !/^[a-f0-9]{64}$/.test(result.content_digest)
    ) {
      return { error: 'unavailable' }
    }
    return {
      candidate: { version_id: id, content_digest: result.content_digest },
    }
  } catch {
    return { error: 'unavailable' }
  }
}
