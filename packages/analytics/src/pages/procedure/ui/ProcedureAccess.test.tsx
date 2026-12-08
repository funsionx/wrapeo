// @vitest-environment jsdom

import { act, type ReactNode } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import type { Procedure, VersionSummary } from '@/entities/catalog'
import type { AgentToken, AgentTokenPage } from '@/features/manage-agent-tokens'
import type {
  AccessResult,
  ProcedureAccess as AccessState,
} from '@/features/manage-procedure-access'
import { ProcedureAccess } from './ProcedureAccess'

const invalidate = vi.hoisted(() => vi.fn())
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => (
    <a href="/versions/exact">{children}</a>
  ),
  useRouter: () => ({ invalidate }),
}))

const active = '00000000-0000-0000-0000-000000000001'
const previous = '00000000-0000-0000-0000-000000000002'
const agent = '00000000-0000-0000-0000-000000000003'
const olderAgent = '00000000-0000-0000-0000-000000000004'
const procedure: Procedure = {
  id: '00000000-0000-0000-0000-000000000005',
  slug: 'weather',
  active_version_id: active,
  protected: true,
  protection_enabled: true,
}
const rows: VersionSummary[] = [active, previous].map((id) => ({
  id,
  slug: procedure.slug,
  procedure_id: procedure.id,
  parent_version_id: null,
  content_digest: 'digest',
  created_at: new Date('2026-01-01T00:00:00Z'),
  is_active: id === active,
  uses_credentials: false,
}))
const token: AgentToken = {
  id: agent,
  name: 'Search agent',
  scopes: ['catalog:read'],
  created_at: '2026-01-01T00:00:00Z',
  expires_at: '9999-12-31T00:00:00Z',
}
const access: AccessState = {
  protected: true,
  revision: 23,
  grants: [{ versionId: active, tokenId: agent, agentName: token.name }],
}
const fetchCore = vi.fn<typeof fetch>()
const loadGrants =
  vi.fn<(cursor: string) => Promise<AccessResult<AccessState>>>()
const loadTokens =
  vi.fn<
    (cursor: string) => Promise<{ data: AgentTokenPage } | { error: string }>
  >()
let container: HTMLDivElement
let root: Root

beforeEach(() => {
  vi.resetAllMocks()
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  vi.stubGlobal('fetch', fetchCore)
  fetchCore.mockImplementation(async () => new Response(null, { status: 204 }))
  container = document.createElement('div')
  document.body.append(container)
  root = createRoot(container)
})

afterEach(async () => {
  await act(async () => root.unmount())
  container.remove()
  vi.unstubAllGlobals()
})

async function render(
  result?: AccessResult<AccessState | null>,
  record = procedure,
  versions = rows,
) {
  await act(async () =>
    root.render(
      <ProcedureAccess
        procedure={record}
        rows={versions}
        result={result}
        loadTokens={loadTokens}
        loadGrants={loadGrants}
      />,
    ),
  )
}

async function click(label: string) {
  const button = [...container.querySelectorAll('button')].find(
    (item) => item.textContent?.trim() === label,
  )
  if (!button) throw new Error(`Missing button ${label}`)
  await act(async () => button.click())
}

test('browses past unusable tokens and grants access to the selected exact version', async () => {
  loadTokens
    .mockResolvedValueOnce({
      data: {
        tokens: [
          { ...token, revoked_at: '2026-02-01T00:00:00Z' },
          { ...token, id: olderAgent, scopes: ['versions:publish'] },
        ],
        next_cursor: agent,
      },
    })
    .mockResolvedValueOnce({
      data: {
        tokens: [{ ...token, id: olderAgent, name: 'Older usable agent' }],
      },
    })
    .mockResolvedValueOnce({ data: { tokens: [token] } })
  await render({ data: access })
  const version = container.querySelector<HTMLSelectElement>(
    'select[name=version]',
  )
  expect(version?.value).toBe(active)
  expect(container.textContent).toContain(token.name)
  await click('Browse agent tokens')
  expect(container.textContent).toContain('No usable tokens on this page.')
  await click('Older tokens')
  expect(loadTokens).toHaveBeenLastCalledWith(agent)
  expect(
    container.querySelector<HTMLSelectElement>('select[name=token]')?.value,
  ).toBe(olderAgent)
  if (!version) throw new Error('Missing version selector')
  version.value = previous
  const form = container.querySelector('form')
  await act(async () => {
    form?.dispatchEvent(
      new Event('submit', { bubbles: true, cancelable: true }),
    )
  })
  expect(fetchCore).toHaveBeenCalledWith(
    `/procedures/${procedure.id}`,
    expect.objectContaining({
      method: 'PUT',
      body: JSON.stringify({ versionId: previous, tokenId: olderAgent }),
    }),
  )
  expect(container.textContent).toContain('Access granted.')
  await click('Newest tokens')
  expect(loadTokens).toHaveBeenLastCalledWith('')
})

test('revokes an existing grant and requires confirmation before disabling procedure-wide protection', async () => {
  await render({ data: access })
  await click('Revoke access')
  expect(fetchCore).toHaveBeenLastCalledWith(
    `/procedures/${procedure.id}`,
    expect.objectContaining({
      method: 'DELETE',
      body: JSON.stringify({ versionId: active, tokenId: agent }),
    }),
  )
  expect(container.textContent).toContain('Access revoked.')
  await click('Turn off procedure-wide protection')
  expect(container.textContent).toContain(
    'clears grants for versions without secrets',
  )
  await click('Cancel')
  expect(fetchCore).toHaveBeenCalledTimes(1)
  await click('Turn off procedure-wide protection')
  await click('Turn off protection and clear grants')
  expect(fetchCore).toHaveBeenLastCalledWith(
    `/procedures/${procedure.id}`,
    expect.objectContaining({
      method: 'PUT',
      body: JSON.stringify({ protected: false, expected_revision: 23 }),
    }),
  )
  expect(container.textContent).toContain('Protection updated.')
})

test('makes public procedures protected and renders safe failures for failed changes and list requests', async () => {
  await render(
    { data: { protected: false, grants: [] } },
    { ...procedure, protected: false, protection_enabled: false },
  )
  fetchCore.mockResolvedValueOnce(
    Response.json({ error: 'conflict' }, { status: 409 }),
  )
  await click('Protect all versions')
  expect(container.querySelector('[role=alert]')?.textContent).toContain(
    'conflicts with the current access settings',
  )
  expect(invalidate).not.toHaveBeenCalled()
  await click('Protect all versions')
  expect(invalidate).toHaveBeenCalledOnce()
  await render({ error: 'unavailable' })
  await click('Try again')
  expect(invalidate).toHaveBeenCalledTimes(2)
  await render({ data: { ...access, grants: [] } })
  loadTokens.mockRejectedValueOnce(new Error('private data'))
  await click('Browse agent tokens')
  expect(container.querySelector('[role=alert]')?.textContent).toBe(
    'Could not load agent tokens. Try again.',
  )
  applyExpiredTokenPage()
  await click('Browse agent tokens')
  expect(container.textContent).toContain('No usable tokens on this page.')
  await render({ data: access }, { ...procedure, active_version_id: null }, [])
  expect(container.textContent).toContain(
    'Open a page of publication history to choose a version.',
  )
})

function applyExpiredTokenPage() {
  loadTokens.mockResolvedValueOnce({
    data: { tokens: [{ ...token, expires_at: '2000-01-01T00:00:00Z' }] },
  })
}

test('keeps credential-backed versions grantable when procedure-wide protection is disabled', async () => {
  const credentialVersions = [{ ...rows[0], uses_credentials: true }, rows[1]]
  await render(
    { data: { protected: true, grants: [] } },
    { ...procedure, protection_enabled: false },
    credentialVersions,
  )
  expect(container.textContent).toContain(
    'Versions with secrets always require an individual grant.',
  )
  const select = container.querySelector<HTMLSelectElement>(
    'select[name=version]',
  )
  expect([...(select?.options ?? [])].map((option) => option.value)).toEqual([
    active,
  ])
  expect(container.textContent).toContain('Protect all versions')
  expect(container.textContent).not.toContain('Make public')

  await render(
    { data: { protected: false, grants: [] } },
    {
      ...procedure,
      protected: false,
      protection_enabled: false,
      active_version_id: previous,
    },
    credentialVersions,
  )
  expect(
    [...container.querySelectorAll('select[name=version] option')].map(
      (option) => (option as HTMLOptionElement).value,
    ),
  ).toEqual([active])
})

test('combines grant pages from one revision and refreshes when a later page is stale', async () => {
  await render({ data: { ...access, nextCursor: 'first-page' } })
  loadGrants
    .mockResolvedValueOnce({
      data: {
        ...access,
        grants: [
          {
            versionId: previous,
            tokenId: olderAgent,
            agentName: 'Second page agent',
          },
        ],
        nextCursor: 'second-page',
      },
    })
    .mockResolvedValueOnce({ error: 'conflict' })
  await click('Load more grants')
  expect(loadGrants).toHaveBeenLastCalledWith('first-page')
  expect(container.textContent).toContain(token.name)
  expect(container.textContent).toContain('Second page agent')
  await click('Load more grants')
  expect(loadGrants).toHaveBeenLastCalledWith('second-page')
  expect(invalidate).toHaveBeenCalledOnce()
  expect(container.querySelector('[role=alert]')?.textContent).toContain(
    'The grants changed',
  )
})

test('requires a new confirmation after grant changes invalidate a make-public attempt', async () => {
  await render({ data: access })
  await click('Turn off procedure-wide protection')
  await render({ data: { ...access, revision: 24 } })
  fetchCore.mockResolvedValueOnce(
    Response.json({ error: 'conflict' }, { status: 409 }),
  )
  await click('Turn off protection and clear grants')
  expect(fetchCore).toHaveBeenLastCalledWith(
    `/procedures/${procedure.id}`,
    expect.objectContaining({
      body: JSON.stringify({ protected: false, expected_revision: 23 }),
    }),
  )
  expect(invalidate).toHaveBeenCalledOnce()
  expect(container.querySelector('[role=alert]')?.textContent).toContain(
    'Review the grants and confirm again.',
  )
  await click('Turn off procedure-wide protection')
  await click('Turn off protection and clear grants')
  expect(fetchCore).toHaveBeenLastCalledWith(
    `/procedures/${procedure.id}`,
    expect.objectContaining({
      body: JSON.stringify({ protected: false, expected_revision: 24 }),
    }),
  )
})
