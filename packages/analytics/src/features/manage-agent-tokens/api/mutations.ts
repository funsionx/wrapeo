import {
  clearedTokens,
  issuedToken,
  revokedToken,
  type TokenError,
  type TokenIssue,
} from '../model/token'

const errors: Record<TokenError, string> = {
  forbidden: 'Your Analytics session cannot manage agent tokens.',
  invalid: 'Check the token name, scopes, and expiration.',
  missing: 'The token could not be found.',
  limited: 'Too many requests. Wait a moment and try again.',
  unavailable:
    'Could not confirm the change with Core. Check the token list before trying again.',
}

async function mutate<T>(
  method: 'POST' | 'DELETE',
  body: TokenIssue | { id: string } | undefined,
  parse: (value: unknown) => T | null,
  path = '/agent-tokens',
): Promise<{ data: T } | { error: string }> {
  try {
    const response = await fetch(path, {
      method,
      credentials: 'same-origin',
      headers: body && { 'Content-Type': 'application/json' },
      cache: 'no-store',
      redirect: 'error',
      body: JSON.stringify(body),
    })
    const value = await response.json()
    if (response.ok) {
      const data = parse(value)
      if (data) return { data }
    } else if (
      typeof value?.error === 'string' &&
      Object.hasOwn(errors, value.error)
    ) {
      return { error: errors[value.error as TokenError] }
    }
  } catch {
    // Surface a safe message if the network or response is unusable.
  }
  return { error: errors.unavailable }
}

export function createToken(input: TokenIssue) {
  return mutate('POST', input, issuedToken)
}

export function revokeToken(id: string) {
  return mutate('DELETE', { id }, revokedToken)
}

export function clearRevokedTokens() {
  return mutate('DELETE', undefined, clearedTokens, '/api/revoked-agent-tokens')
}
