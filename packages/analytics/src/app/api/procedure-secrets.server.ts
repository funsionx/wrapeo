import { getCookie, setCookie } from '@tanstack/react-start/server'
import { recordId } from '@/entities/catalog'
import {
  currentUser,
  publicOrigin,
  sameOrigin,
} from '@/features/admin-session/index.server'
import {
  approveSecrets,
  asObject,
  exchangeSecretInvitation,
  type InvitationError,
  inviteSecretSetup,
  maxSecretBytes,
  procedureSlug,
  readOwnSecrets,
  type SecretError,
  type SetupState,
  secretName,
  setupCredential,
  setupPath,
  setupVersion,
  updateOwnSecret,
  validSecretValue,
} from '@/features/manage-procedure-secrets/index.server'
import { agentAdminConnection, coreOrigin } from '@/shared/config/core.server'
import { readBoundedText } from '@/shared/lib/bounded-text.server'

const headers = { 'Cache-Control': 'private, no-store' }
const status: Record<SecretError, number> = {
  unauthorized: 401,
  forbidden: 403,
  invalid: 422,
  missing: 404,
  conflict: 409,
  limited: 429,
  unavailable: 502,
}

function failed(error: SecretError, statusCode = status[error]) {
  return Response.json({ error }, { status: statusCode, headers })
}

function targetedInvitationError(error: InvitationError, status: number) {
  return Response.json({ error }, { status, headers })
}

function setupCookie() {
  const secure = publicOrigin().protocol === 'https:'
  return {
    name: secure
      ? '__Host-wrapeo_procedure_secrets'
      : 'wrapeo_procedure_secrets_local',
    options: { secure, httpOnly: true, sameSite: 'strict' as const, path: '/' },
  }
}

function setupToken() {
  const token = getCookie(setupCookie().name)
  return setupCredential(token, 'session') ? token : null
}

function clearSetupCookie() {
  const { name, options } = setupCookie()
  setCookie(name, '', { ...options, maxAge: 0 })
}

function setupRedirect(
  slug?: string | null,
  notice?: string,
  version?: string,
) {
  const search = new URLSearchParams()
  if (slug) search.set('slug', slug)
  if (version) search.set('version', version)
  if (notice) search.set('notice', notice)
  return new Response(null, {
    status: 303,
    headers: {
      ...headers,
      Location: `${setupPath}${search.size ? `?${search}` : ''}`,
    },
  })
}

function contentType(request: Request) {
  return request.headers.get('Content-Type')?.split(';')[0].trim().toLowerCase()
}

export async function readSecretSetup(
  slug: string,
  requestedVersion?: string,
): Promise<SetupState> {
  const origin = coreOrigin(process.env.WRAPEO_ANALYTICS_CORE_URL)
  if (!origin) return { error: 'unavailable' }
  const token = setupToken()
  if (!token) return { needsInvitation: true }
  const version = setupVersion(requestedVersion)
  if (version === 'invalid') return { invalidVersion: true }
  const selected = procedureSlug(slug)
  return selected
    ? readOwnSecrets({ origin, token }, selected, version || undefined)
    : { chooseProcedure: true }
}

export async function mutateSecretSetup(request: Request) {
  if (!sameOrigin()) return failed('forbidden')
  if (contentType(request) !== 'application/x-www-form-urlencoded')
    return failed('invalid', 415)

  let form: URLSearchParams
  try {
    // URL encoding can triple the byte size of a submitted secret.
    const raw = await readBoundedText(request.body, maxSecretBytes * 3 + 1024)
    if (raw === null) return failed('invalid', 413)
    form = new URLSearchParams(raw)
  } catch {
    return failed('invalid')
  }

  const intent = form.get('intent')
  const slug = procedureSlug(form.get('slug'))
  const selectedVersion = setupVersion(form.get('version'))
  if (intent === 'sign-out') {
    clearSetupCookie()
    return setupRedirect()
  }
  if (selectedVersion === 'invalid')
    return setupRedirect(slug, 'invalid-version')
  const redirect = (notice?: string) =>
    setupRedirect(slug, notice, selectedVersion)
  const origin = coreOrigin(process.env.WRAPEO_ANALYTICS_CORE_URL)
  if (!origin) return redirect('unavailable')
  if (intent === 'accept') {
    const invitation = form.get('invitation')
    if (!setupCredential(invitation, 'invitation'))
      return redirect('invite-invalid')
    const result = await exchangeSecretInvitation(origin, invitation)
    if ('error' in result) {
      const retryable =
        result.error === 'unavailable' || result.error === 'limited'
      return redirect(retryable ? result.error : 'invite-invalid')
    }
    const remaining = Math.floor(
      (Date.parse(result.data.expires_at) - Date.now()) / 1000,
    )
    if (remaining <= 0) return redirect('invite-invalid')
    const { name, options } = setupCookie()
    setCookie(name, result.data.token, { ...options, maxAge: remaining })
    return redirect()
  }
  const token = setupToken()
  if (!token) return redirect('unauthorized')
  const version = recordId(form.get('version_id'))?.toLowerCase()
  if (selectedVersion && selectedVersion !== version)
    return redirect('invalid-version')
  const name = form.get('name')
  const value = form.get('value')
  if (
    !slug ||
    !version ||
    !secretName(name) ||
    (intent !== 'save' && intent !== 'remove')
  )
    return redirect('invalid')
  if (intent === 'save' && !validSecretValue(value)) return redirect('invalid')
  const result = await updateOwnSecret(
    { origin, token },
    slug,
    name,
    version,
    intent === 'save' ? value : null,
    Boolean(selectedVersion),
  )
  if ('error' in result) {
    if (result.error === 'unauthorized') clearSetupCookie()
    return redirect(result.error)
  }
  return redirect(intent === 'save' ? 'saved' : 'removed')
}

export async function manageSecretAdministration(request: Request) {
  const username = currentUser()
  const connection = username && agentAdminConnection(username)
  if (!connection || !sameOrigin()) return failed('forbidden')
  if (contentType(request) !== 'application/json') return failed('invalid', 415)

  let body: Record<string, unknown> | null
  try {
    const raw = await readBoundedText(request.body, 4096)
    if (raw === null) return failed('invalid', 413)
    body = asObject(JSON.parse(raw))
  } catch {
    return failed('invalid')
  }

  if (body?.intent === 'invite') {
    const id = recordId(body.agent_token_id)
    const slug = procedureSlug(body.procedure_slug)
    const version = setupVersion(body.version_id)
    if (
      !id ||
      (body.procedure_slug !== undefined && !slug) ||
      version === 'invalid' ||
      (version && !slug)
    )
      return failed('invalid')

    const result = await inviteSecretSetup(connection, id, {
      ...(slug ? { procedure_slug: slug } : {}),
      ...(version ? { version_id: version } : {}),
    })
    if ('error' in result) {
      if (slug && result.error === 'forbidden')
        return targetedInvitationError('grant-required', 403)
      if (slug && result.error === 'missing')
        return targetedInvitationError('procedure-unavailable', 404)
      return failed(result.error)
    }
    return Response.json(result.data, { status: 201, headers })
  }
  const slug = procedureSlug(body?.slug)
  const version = recordId(body?.version_id)
  if (body?.intent !== 'approve' || !slug || !version) return failed('invalid')
  const result = await approveSecrets(connection, slug, version)
  return 'error' in result
    ? failed(result.error)
    : new Response(null, { status: 204, headers })
}
