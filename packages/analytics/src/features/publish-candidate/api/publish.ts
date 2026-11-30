import { recordId } from '@/entities/catalog'
import { maxSourceBytes, publicationErrorText } from '../model/publication'

export async function submitCandidate(parent: string, source: string) {
  try {
    if (new TextEncoder().encode(source).length > maxSourceBytes) {
      return { error: publicationErrorText.too_large }
    }
    const response = await fetch(`/versions/${encodeURIComponent(parent)}`, {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'text/plain;charset=UTF-8' },
      body: source,
      redirect: 'error',
    })
    const body = await response.json()
    if (!response.ok) {
      const error = body?.error
      return {
        error:
          typeof error === 'string' &&
          Object.hasOwn(publicationErrorText, error)
            ? publicationErrorText[error as keyof typeof publicationErrorText]
            : publicationErrorText.unavailable,
      }
    }
    const id = recordId(body?.version_id)
    return id ? { id } : { error: publicationErrorText.unavailable }
  } catch {
    return { error: publicationErrorText.unavailable }
  }
}
