import {
  administrationPath,
  asObject,
  type InvitationError,
  type InvitationTarget,
  parseInvitation,
} from '../model/secrets'

async function mutate(input: Record<string, string>) {
  return fetch(administrationPath, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input),
    redirect: 'error',
  })
}

export async function approveVersion(slug: string, versionId: string) {
  const response = await mutate({
    intent: 'approve',
    slug,
    version_id: versionId,
  })
  if (response.status !== 204) throw new Error('Approval failed')
}

export async function createInvitation(
  tokenId: string,
  target: InvitationTarget,
): Promise<
  | { data: NonNullable<ReturnType<typeof parseInvitation>> }
  | { error: InvitationError }
> {
  const response = await mutate({
    intent: 'invite',
    agent_token_id: tokenId,
    ...target,
  })
  const body: unknown = await response.json()
  const error = asObject(body)?.error
  if (response.status === 403 && error === 'grant-required') return { error }
  if (response.status === 404 && error === 'procedure-unavailable')
    return { error }
  if (response.status !== 201) throw new Error('Invitation failed')
  const result = parseInvitation(body)
  if (!result) throw new Error('Invalid invitation')
  return { data: result }
}
