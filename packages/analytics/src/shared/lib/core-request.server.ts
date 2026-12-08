import type { CoreConnection } from '@/shared/config/core.server'
import { readBoundedText } from './bounded-text.server'

type CoreRequest<T, E extends string> = {
  method: 'GET' | 'POST' | 'PUT' | 'DELETE'
  status: number | readonly number[]
  parse: (value: unknown) => T | null
  errors: Partial<Record<number, E>>
  body?: unknown
  maxBytes?: number
}

export async function requestCore<T, E extends string>(
  { origin, token }: Omit<CoreConnection, 'token'> & { token?: string },
  path: string,
  {
    method,
    status,
    parse,
    errors,
    body,
    maxBytes = 1024 * 1024,
  }: CoreRequest<T, E>,
): Promise<{ data: T } | { error: E | 'unavailable' }> {
  try {
    const response = await fetch(new URL(path, origin), {
      method,
      headers: {
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
        Accept: 'application/json',
        ...(body !== undefined ? { 'Content-Type': 'application/json' } : {}),
      },
      body: body === undefined ? undefined : JSON.stringify(body),
      redirect: 'error',
      signal: AbortSignal.timeout(8000),
    })
    const accepted =
      typeof status === 'number'
        ? response.status === status
        : status.includes(response.status)
    if (!accepted) {
      void response.body?.cancel().catch(() => undefined)
      return { error: errors[response.status] ?? 'unavailable' }
    }

    const text = await readBoundedText(response.body, maxBytes)
    const result = text === null ? null : parse(text ? JSON.parse(text) : null)
    return result === null ? { error: 'unavailable' } : { data: result }
  } catch {
    return { error: 'unavailable' }
  }
}
