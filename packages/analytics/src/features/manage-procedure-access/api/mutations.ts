import type { AccessError, GrantTarget } from '../model/access'

const messages: Record<AccessError, string> = {
  forbidden: 'Your Analytics session cannot manage procedure access.',
  invalid: 'Check the protection setting, token, and version.',
  missing: 'The procedure, token, or version could not be found.',
  conflict:
    'This change conflicts with the current access settings. Refresh and try again.',
  limited: 'Too many requests. Wait a moment and try again.',
  unavailable:
    'Could not confirm the change with Core. Refresh before trying again.',
}

export async function updateAccess(
  id: string,
  method: 'PUT' | 'DELETE',
  body: { protected: boolean } | GrantTarget,
) {
  try {
    const response = await fetch(`/procedures/${encodeURIComponent(id)}`, {
      method,
      credentials: 'same-origin',
      cache: 'no-store',
      redirect: 'error',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    })
    if (response.ok) return null
    const result = await response.json()
    if (
      typeof result?.error === 'string' &&
      Object.hasOwn(messages, result.error)
    ) {
      return messages[result.error as AccessError]
    }
  } catch {
    // Surface a safe message if the network or response is unusable.
  }
  return messages.unavailable
}
