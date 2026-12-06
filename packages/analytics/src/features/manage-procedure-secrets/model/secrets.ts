import { recordId } from '@/entities/catalog'

export const setupPath = '/procedure-secrets'
export const administrationPath = '/api/secret-administration'
export const slugPattern = '[a-z0-9]+(-[a-z0-9]+)*'
export const maxSlugLength = 63
export const versionIdPattern =
  '[A-Fa-f0-9]{8}(?:-[A-Fa-f0-9]{4}){3}-[A-Fa-f0-9]{12}'
export const maxSecretBytes = 4096
export const secretValuePattern = String.raw`[\x21-\x7E]+`
const secretValueRegex = new RegExp(`^${secretValuePattern}$`)
const slugRegex = new RegExp(`^${slugPattern}$`)

export function setupVersion(value: unknown) {
  return value == null || value === ''
    ? ''
    : (recordId(value)?.toLowerCase() ?? 'invalid')
}

export function procedureSlug(value: unknown) {
  return typeof value === 'string' &&
    value.length <= maxSlugLength &&
    slugRegex.test(value)
    ? value
    : null
}

export function secretName(value: unknown): value is string {
  return typeof value === 'string' && /^[A-Z_][A-Z0-9_]{0,63}$/.test(value)
}

const setupTokens = {
  invitation: /^wei_[A-Za-z0-9_-]{42}[AEIMQUYcgkosw048]$/,
  session: /^wes_[A-Za-z0-9_-]{42}[AEIMQUYcgkosw048]$/,
}

export function setupCredential(
  value: unknown,
  kind: keyof typeof setupTokens,
): value is string {
  return typeof value === 'string' && setupTokens[kind].test(value)
}

export function validSecretValue(value: unknown): value is string {
  return (
    typeof value === 'string' &&
    value.length <= maxSecretBytes &&
    secretValueRegex.test(value)
  )
}

export type InvitationTarget = {
  procedure_slug?: string
  version_id?: string
}
export type InvitationError = 'grant-required' | 'procedure-unavailable'

export type SecretSlot = { name: string; configured: boolean }
export type SecretOperation = {
  name: string
  url: string
  secret: string
  query: string[]
  fields: string[]
}
export type ProcedureSecrets = {
  version_id: string
  approved: boolean
  slots: SecretSlot[]
  operations: SecretOperation[]
}
export type SecretError =
  | 'unauthorized'
  | 'forbidden'
  | 'missing'
  | 'invalid'
  | 'conflict'
  | 'limited'
  | 'unavailable'
export type SecretResult<T> = { data: T } | { error: SecretError }
export type SetupState =
  | SecretResult<ProcedureSecrets>
  | { needsInvitation: true }
  | { chooseProcedure: true }
  | { invalidVersion: true }

export function asObject(input: unknown): Record<string, unknown> | null {
  return input !== null && typeof input === 'object' && !Array.isArray(input)
    ? (input as Record<string, unknown>)
    : null
}

function slot(input: unknown): SecretSlot | null {
  const row = asObject(input)
  return secretName(row?.name) && typeof row.configured === 'boolean'
    ? { name: row.name, configured: row.configured }
    : null
}

function strings(input: unknown): input is string[] {
  return Array.isArray(input) && input.every((item) => typeof item === 'string')
}

function operation(input: unknown): SecretOperation | null {
  const row = asObject(input)
  if (
    !row ||
    typeof row.name !== 'string' ||
    typeof row.secret !== 'string' ||
    typeof row.url !== 'string' ||
    !strings(row.fields)
  )
    return null
  const query = row.query ?? []
  if (!strings(query)) return null
  const { name, url, secret, fields } = row
  return { name, url, secret, query, fields }
}

export function parseProcedureSecrets(input: unknown): ProcedureSecrets | null {
  const row = asObject(input)
  const version_id = recordId(row?.version_id)
  if (
    !row ||
    !version_id ||
    typeof row.approved !== 'boolean' ||
    !Array.isArray(row.slots) ||
    !Array.isArray(row.operations)
  )
    return null
  const slots = row.slots.map(slot)
  const operations = row.operations.map(operation)
  if (
    !slots.every((value) => value !== null) ||
    !operations.every((value) => value !== null)
  )
    return null
  return { version_id, approved: row.approved, slots, operations }
}

export function parseExchange(input: unknown, key: 'invitation' | 'session') {
  const row = asObject(input)
  const token = row?.[key]
  const expires_at = row?.expires_at
  return setupCredential(token, key) &&
    typeof expires_at === 'string' &&
    Number.isFinite(Date.parse(expires_at))
    ? { token, expires_at }
    : null
}

export function parseInvitation(input: unknown) {
  const credential = parseExchange(input, 'invitation')
  if (!credential) return null
  const version_id = recordId(asObject(input)?.version_id)
  return {
    invitation: credential.token,
    expires_at: credential.expires_at,
    ...(version_id ? { version_id } : {}),
  }
}
