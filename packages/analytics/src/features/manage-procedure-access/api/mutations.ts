import type {
  AccessError,
  GrantTarget,
  ProtectionMutation,
} from '../model/access'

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
  body: ProtectionMutation | GrantTarget,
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
      const code = result.error as AccessError
      return { code, message: messages[code] }
    }
  } catch {
    // Surface a safe message if the network or response is unusable.
  }
  return { code: 'unavailable' as const, message: messages.unavailable }
}

export async function removeProcedure(id: string) {
  try {
    const response = await fetch(`/api/procedures/${encodeURIComponent(id)}`, {
      method: 'DELETE',
      credentials: 'same-origin',
      cache: 'no-store',
      redirect: 'error',
    })
    if (response.status === 204) return null
    if (
      response.status === 403 ||
      response.status === 404 ||
      response.status === 429
    )
      return messages[
        response.status === 403
          ? 'forbidden'
          : response.status === 404
            ? 'missing'
            : 'limited'
      ]
  } catch {
    // Surface the same error when Core cannot confirm the action.
  }
  return 'Could not confirm deletion. Refresh the procedure list before trying again.'
}
