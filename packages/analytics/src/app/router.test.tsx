import {
  createMemoryHistory,
  RouterProvider,
  redirect,
} from '@tanstack/react-router'
import { renderToReadableStream } from 'react-dom/server'
import { beforeEach, expect, test, vi } from 'vitest'
import type { Procedure, Run, Version } from '@/entities/catalog'
import { guest, session } from '@/features/admin-session'
import { loadAgentTokens } from './api/agent-tokens'
import * as catalog from './api/catalog'
import { loadSecretSetup } from './api/procedure-secrets'
import { getRouter } from './router'

vi.mock('./styles/index.css?url', () => ({ default: '/test-analytics.css' }))
vi.mock('./api/procedure-secrets', () => ({ loadSecretSetup: vi.fn() }))
vi.mock('./api/agent-tokens', () => ({ loadAgentTokens: vi.fn() }))
vi.mock('./api/catalog', () => ({
  loadOverview: vi.fn(),
  loadActivity: vi.fn(),
  loadProcedures: vi.fn(),
  loadVersions: vi.fn(),
  loadProcedureGrants: vi.fn(),
  loadVersion: vi.fn(),
  loadRuns: vi.fn(),
  loadRun: vi.fn(),
}))
vi.mock('@/features/admin-session', () => ({
  guest: vi.fn(),
  session: vi.fn(),
}))
vi.mock('@/features/admin-session/index.server', () => ({
  configuredAdmins: vi.fn(),
  signInResponse: vi.fn(),
  signOutResponse: vi.fn(),
}))
vi.mock('@/entities/catalog/index.server', () => ({ databaseReady: vi.fn() }))

const procedureId = '00000000-0000-0000-0000-000000000001'
const versionId = '00000000-0000-0000-0000-000000000002'
const runId = '00000000-0000-0000-0000-000000000003'
const timestamp = new Date('2026-01-10T08:30:00Z')
const procedure: Procedure = {
  id: procedureId,
  slug: 'weather-outlook',
  active_version_id: versionId,
  protected: false,
  protection_enabled: false,
}
const version: Version = {
  id: versionId,
  procedure_id: procedureId,
  slug: procedure.slug,
  parent_version_id: null,
  content_digest: 'sha256:default',
  created_at: timestamp,
  is_active: true,
  uses_credentials: false,
  manifest: '{"kind":"procedure"}',
  source: 'export const payload = "<script>payload</script>"',
}
const run: Run = {
  id: runId,
  version_id: versionId,
  procedure_id: procedureId,
  slug: procedure.slug,
  executor_kind: 'worker',
  status: 'failed',
  queued_at: null,
  started_at: timestamp,
  deadline_at: new Date(timestamp.getTime() + 3000),
  finished_at: new Date(timestamp.getTime() + 2000),
  input: '{"city":"Moscow"}',
  output: null,
  error: '{"code":"busy"}',
}

async function routeTo(path: string) {
  const router = getRouter()
  router.update({ history: createMemoryHistory({ initialEntries: [path] }) })
  await router.load()
  return router
}

async function redirectLocation(path: string) {
  const router = await routeTo(path)
  const result = router._serverResult
  return result?.type === 'redirect'
    ? result.redirect.headers.get('Location')
    : undefined
}

async function render(path: string) {
  const router = await routeTo(path)
  const stream = await renderToReadableStream(
    <RouterProvider router={router} />,
  )
  return new Response(stream).text()
}

beforeEach(() => {
  vi.resetAllMocks()
  vi.mocked(session).mockResolvedValue({
    username: 'operator',
    canManageAgentTokens: false,
  })
  vi.mocked(guest).mockResolvedValue(undefined)
})

test('renders sign-in notices and guards administrator routes before loading catalog data', async () => {
  const html = await render('/sign-in?notice=invalid')
  expect(html).toContain('The username or password is incorrect.')
  expect(html).toContain('role="alert"')
  expect(html).toContain('autoComplete="current-password"')
  expect(html).toContain('action="/sign-in" method="post"')
  expect(await render('/sign-in?notice=limited')).toContain(
    'Too many sign-in attempts',
  )
  expect(await render('/sign-in?notice=unavailable')).toContain(
    'Sign-in is temporarily unavailable.',
  )
  expect(await redirectLocation('/sign-in?notice=bogus')).toBe('/sign-in')
  expect(await render('/sign-in')).not.toContain('role="alert"')
  vi.mocked(session).mockRejectedValue(redirect({ to: '/sign-in' }))
  expect(await redirectLocation('/procedures')).toBe('/sign-in')
  expect(catalog.loadProcedures).not.toHaveBeenCalled()
  vi.mocked(guest).mockRejectedValue(redirect({ to: '/' }))
  expect(await redirectLocation('/sign-in')).toBe('/')
})

test('renders summary counts, selected navigation, and asynchronous run activity', async () => {
  vi.mocked(catalog.loadOverview).mockResolvedValue({
    procedures: '1',
    versions: '2',
    queued: '0',
    running: '0',
    runs_24h: '3',
    attention_24h: '1',
  })
  vi.mocked(catalog.loadActivity).mockResolvedValue([run])
  const html = await render('/')
  expect(html).toContain('Published versions')
  expect(html).toContain('href="/runs"')
  expect(html).toContain('aria-current="page"')
  expect(html).toContain('Skip to content')
  expect(html).toContain('/sign-out')
  expect(html).toContain('operator')
  expect(html).toContain('Recent runs')
  expect(html).toContain(`/runs/${runId}`)
  expect(html).toContain('dateTime="2026-01-10T08:30:00.000Z"')
  vi.mocked(catalog.loadActivity).mockRejectedValue(
    new Error('activity unavailable'),
  )
  expect(await render('/')).toContain('Recent runs are unavailable')
  vi.mocked(catalog.loadActivity).mockResolvedValue([])
  expect(await render('/')).toContain('No runs recorded')
})

test('normalizes catalog searches and preserves filters across pagination', async () => {
  vi.mocked(catalog.loadProcedures).mockResolvedValue({
    rows: [
      {
        ...procedure,
        protected: true,
        protection_enabled: true,
        description: 'Summarize weather.',
      },
      {
        id: runId,
        slug: 'inactive',
        active_version_id: null,
        protected: false,
        protection_enabled: false,
        description: null,
      },
    ],
    hasMore: true,
  })
  expect(await redirectLocation('/procedures?q=%20weather%20&page=02')).toBe(
    '/procedures?q=weather&page=2',
  )
  const html = await render('/procedures?q=weather&page=2')
  expect(catalog.loadProcedures).toHaveBeenCalledWith({
    data: { q: 'weather', page: 2 },
  })
  expect(html).toContain(`/procedures/${procedureId}`)
  expect(html).toContain(`/versions/${versionId}`)
  expect(html).toContain('No active version')
  expect(html).toContain('Protected procedure')
  expect(html).toContain('Summarize weather.')
  expect(html).not.toContain('<table')
  expect(html).toContain('/procedures?q=weather')
  expect(html).toContain('/procedures?q=weather&amp;page=3')
  vi.mocked(catalog.loadProcedures).mockResolvedValue({
    rows: [],
    hasMore: false,
  })
  expect(await render('/procedures?q=weather')).toContain(
    'No procedures match this filter',
  )
  expect(await render('/procedures?page=2')).toContain(
    'No procedures on this page',
  )
  expect(await render('/procedures')).toContain('No procedures published')
})

test('renders filtered runs, empty states, and bounded form controls', async () => {
  vi.mocked(catalog.loadRuns).mockResolvedValue({ rows: [], hasMore: false })
  const invalid = await render(
    '/runs?from=2026-10-10&to=2026-10-01&status=failed',
  )
  expect(catalog.loadRuns).toHaveBeenCalledWith({
    data: {
      q: '',
      page: 1,
      status: 'failed',
      from: '2026-10-10',
      to: '2026-10-01',
      version: '',
    },
  })
  expect(invalid).toContain('Check the date range')
  expect(invalid).toContain('max="9999-12-31"')
  expect(invalid).toContain('value="failed" selected=""')
  expect(await render('/runs?status=running')).toContain(
    'No runs match these filters',
  )
  expect(await render('/runs?page=2')).toContain('No runs on this page')
  expect(await render('/runs')).toContain('No runs recorded')
  vi.mocked(catalog.loadRuns).mockResolvedValue({ rows: [run], hasMore: true })
  const populated = await render('/runs?q=weather&page=2')
  expect(populated).toContain(`/runs/${runId}`)
  expect(populated).toContain('page=3')
  expect(populated).toContain('href="/runs?q=weather"')
})

test('renders procedure history and both empty history states', async () => {
  const path = `/procedures/${procedureId}`
  vi.mocked(catalog.loadVersions).mockResolvedValue({
    procedure,
    rows: [version, { ...version, id: runId, is_active: false }],
    hasMore: true,
  })
  const html = await render(`${path}?page=2`)
  expect(catalog.loadVersions).toHaveBeenCalledWith({
    data: { id: procedureId, page: 2 },
  })
  expect(html).toContain('Version history')
  expect(html).not.toContain('Delete procedure')
  expect(html).toContain(`/versions/${versionId}`)
  expect(html).toContain('Inactive')
  expect(html).toContain('page=3')
  vi.mocked(catalog.loadVersions).mockResolvedValue({
    procedure: { ...procedure, active_version_id: null },
    rows: [],
    hasMore: false,
  })
  expect(await render(path)).toContain('No versions published')
  expect(await render(`${path}?page=2`)).toContain('No versions on this page')
  expect(await render(path)).toContain('No active version')
})

test('renders version details, highlights real payloads, and scopes history to the version', async () => {
  const example = {
    id: procedureId,
    input: '{"precise":9007199254740993}',
    output: '{"count":2}',
  }
  vi.mocked(catalog.loadVersion).mockResolvedValue({
    version,
    recentRuns: [run],
    example,
    canPublish: false,
    secrets: undefined,
  })
  const base = `/versions/${versionId}`
  const html = await render(base)
  expect(catalog.loadVersion).toHaveBeenCalledWith({ data: versionId })
  expect(html).toContain('First version')
  expect(html).toContain('aria-label="Copy source"')
  expect(html).not.toContain('Edit source')
  expect(html).toContain('&lt;script&gt;payload&lt;/script&gt;')
  expect(html).toContain(`/runs/${runId}`)
  expect(html).toContain(`/runs/${example.id}`)
  expect(html).toContain('latest successful run')
  expect(html).toContain('9007199254740993')
  expect(html).toContain(`/procedures/${procedureId}`)
  expect(html).toContain(`/runs?version=${versionId}`)
  const sourceHeading = html.indexOf('<h2 id="source-heading">Source</h2>')
  const flowHeading = html.indexOf('Input → Source execution → Output')
  expect(sourceHeading).toBeGreaterThan(html.indexOf('Last 3 runs'))
  expect(flowHeading).toBeGreaterThan(sourceHeading)
  expect(html.slice(flowHeading)).toContain('>Source execution</h3>')
  expect(html.slice(flowHeading)).not.toContain('JavaScript source')

  vi.mocked(catalog.loadVersion).mockResolvedValue({
    version: {
      ...version,
      parent_version_id: runId,
      is_active: false,
      manifest:
        '{"input_schema":{"type":"object","properties":{"topic":{"type":"string"}}}}',
    },
    recentRuns: [],
    example: null,
    canPublish: true,
    secrets: undefined,
  })
  const later = await render(base)
  expect(later).toContain(`/versions/${runId}`)
  expect(later).toContain('Inactive')
  expect(later).toContain('Edit source')
  expect(later).toContain('No runs recorded for this version')
  expect(later).toContain('Field types from this version')
  expect(later).toContain('topic')
  expect(later).toContain('No output schema defined.')
})

test('renders run duration, status, lineage, and conditional output and error copy', async () => {
  const path = `/runs/${runId}`
  vi.mocked(catalog.loadRun).mockResolvedValue(run)
  const failed = await render(path)
  expect(catalog.loadRun).toHaveBeenCalledWith({ data: runId })
  expect(failed).toContain('2.000')
  expect(failed).toContain(`/procedures/${procedureId}`)
  expect(failed).toContain(`/versions/${versionId}`)
  expect(failed).toContain('This run has no stored output.')
  expect(failed).toContain('busy')
  vi.mocked(catalog.loadRun).mockResolvedValue({
    ...run,
    status: 'running',
    error: null,
    finished_at: null,
  })
  const running = await render(path)
  expect(running).toContain('This run is still running.')
  expect(running).toContain('This run has no stored error.')
  expect(running).toContain('—')
})

test('renders authorized token administration with least-privilege defaults and safe metadata', async () => {
  vi.mocked(catalog.loadOverview).mockResolvedValue({
    procedures: '0',
    versions: '0',
    queued: '0',
    running: '0',
    runs_24h: '0',
    attention_24h: '0',
  })
  vi.mocked(catalog.loadActivity).mockResolvedValue([])
  expect(await render('/')).not.toContain('href="/agent-tokens"')
  vi.mocked(session).mockResolvedValue({
    username: 'operator',
    canManageAgentTokens: true,
  })

  vi.mocked(loadAgentTokens).mockResolvedValue({
    data: {
      tokens: [
        {
          id: runId,
          name: 'Release agent',
          scopes: ['catalog:read'],
          created_at: '2026-01-10T00:00:00Z',
          expires_at: '9999-12-31T00:00:00Z',
        },
        {
          id: procedureId,
          name: 'Old job',
          scopes: ['runs:execute'],
          created_at: '2000-01-01T00:00:00Z',
          expires_at: '2000-02-01T00:00:00Z',
        },
        {
          id: versionId,
          name: 'Revoked job',
          scopes: ['versions:publish'],
          created_at: '2000-01-01T00:00:00Z',
          expires_at: '2000-02-01T00:00:00Z',
          revoked_at: '2000-01-02T00:00:00Z',
        },
      ],
      next_cursor: runId,
    },
  })

  const html = await render('/agent-tokens')
  expect(html).toContain('href="/agent-tokens"')
  expect(html).toContain('Create a token')
  expect(html).toMatch(
    /<header[^>]*>\s*<h2 id="listed-tokens">Issued tokens<\/h2>.*Clear revoked tokens<\/button>.*<\/header>/s,
  )
  expect(html).toContain(
    'type="number" min="1" max="90" step="1" required="" name="ttl_days" value="7"',
  )
  expect(html.match(/checked=""/g)).toHaveLength(2)
  expect(html).toContain('Revoke Release agent')
  expect(html).not.toContain('Revoke Old job')
  expect(html).toContain('Expired')
  expect(html).toContain('Revoked')
  expect(html).toContain(`/agent-tokens?cursor=${runId}`)
  expect(html).not.toContain('New agent token')
  expect(html).not.toContain('WRAPEO_TOKEN')

  vi.mocked(loadAgentTokens).mockResolvedValue({ data: { tokens: [] } })
  expect(await render(`/agent-tokens?cursor=${runId}`)).toContain(
    'No more tokens',
  )
  expect(loadAgentTokens).toHaveBeenLastCalledWith({ data: runId })
  expect(await render('/agent-tokens')).toContain('No tokens issued yet')

  vi.mocked(loadAgentTokens).mockResolvedValue({ error: 'unavailable' })
  expect(await render('/agent-tokens')).toContain('Could not load agent tokens')
})

test('shows queued server runs without execution timestamps or duration', async () => {
  const queued: Run = {
    ...run,
    executor_kind: 'server',
    status: 'queued',
    queued_at: timestamp,
    started_at: null,
    deadline_at: null,
    finished_at: null,
    error: null,
  }
  vi.mocked(catalog.loadRun).mockResolvedValue(queued)
  const detail = await render(`/runs/${runId}`)
  expect(detail).toContain('Queued (UTC)')
  expect(detail).toContain('This run is waiting for a Runner.')
  expect(detail).toContain('>server</dd>')
  expect(detail).not.toContain('NaN')
  vi.mocked(catalog.loadRuns).mockResolvedValue({
    rows: [queued],
    hasMore: false,
  })
  const listing = await render('/runs?status=queued')
  expect(listing).toContain('value="queued" selected=""')
  expect(listing).toContain('dateTime="2026-01-10T08:30:00.000Z"')
})

test('loads the invited procedure independently of administrator sign-in', async () => {
  vi.mocked(session).mockRejectedValue(redirect({ to: '/sign-in' }))
  vi.mocked(loadSecretSetup).mockResolvedValue({ needsInvitation: true })
  expect(await render('/procedure-secrets')).toContain(
    'Ask your administrator for a one-time invitation link.',
  )
  vi.mocked(loadSecretSetup).mockResolvedValue({
    data: {
      version_id: versionId,
      approved: true,
      slots: [
        { name: 'SOME_TOKEN', configured: true },
        { name: 'OTHER_TOKEN', configured: false },
      ],
      operations: [],
    },
  })
  const html = await render('/procedure-secrets?slug=123')
  expect(loadSecretSetup).toHaveBeenLastCalledWith({
    data: { slug: '123', version: '' },
  })
  expect(html).toContain('Configure procedure secrets')
  expect(html).toContain('SOME_TOKEN')
  expect(html).toContain('Configured')
  expect(html).toContain('Replace secret')
  expect(html).toContain('Remove secret')
  expect(html).toContain('OTHER_TOKEN')
  expect(html).toContain('Missing')
  expect(html).toContain('type="password"')
  expect(html).toContain(`name="version_id" value="${versionId}"`)
  expect(html).not.toContain('name="value" value=')
})

test('renders exact-version approval metadata next to the procedure without exposing a stored credential', async () => {
  vi.mocked(catalog.loadVersions).mockResolvedValue({
    procedure,
    rows: [version],
    hasMore: false,
    access: { data: { protected: true, grants: [] } },
    secrets: {
      data: {
        version_id: versionId,
        approved: false,
        slots: [{ name: 'SOME_TOKEN', configured: false }],
        operations: [
          {
            name: 'recentActivity',
            url: 'https://api.example.test/activity',
            secret: '$SOME_TOKEN',
            query: ['limit'],
            fields: ['count'],
          },
        ],
      },
    },
  })
  const html = await render(`/procedures/${procedureId}`)
  expect(html).toContain('Procedure secrets')
  expect(html).toContain('Delete procedure')
  expect(html).toContain('delete its saved secrets')
  expect(html).toContain('Approval required')
  expect(html).toContain('Approve this version')
  expect(html).toContain('https://api.example.test/activity')
  expect(html).toContain('count')
  expect(html).toContain(
    `/agent-tokens?procedure=weather-outlook&amp;version=${versionId}`,
  )
  expect(html).not.toContain('type="password"')
})

test('presents the optional candidate version and preserves it when editing a secret', async () => {
  vi.mocked(loadSecretSetup).mockResolvedValue({
    data: {
      version_id: versionId,
      approved: true,
      slots: [{ name: 'SOME_TOKEN', configured: false }],
      operations: [],
    },
  })
  const html = await render(
    `/procedure-secrets?slug=weather-outlook&version=${versionId}`,
  )
  expect(loadSecretSetup).toHaveBeenLastCalledWith({
    data: { slug: 'weather-outlook', version: versionId },
  })
  expect(html).toContain('Version ID (optional)')
  expect(html).toContain(`name="version" value="${versionId}"`)
  expect(html).toContain(`type="hidden" name="version" value="${versionId}"`)
})

test('explains how to restore access for a setup link created before the grant check', async () => {
  vi.mocked(loadSecretSetup).mockResolvedValue({ error: 'missing' })
  const html = await render('/procedure-secrets?slug=github-profile')
  expect(html).toContain(
    'Ask your administrator to grant the invitation’s agent token access to the exact version.',
  )
  expect(html).toContain('github-profile')
  expect(html).not.toContain('type="password"')
})

test('shows a labeled delete control on catalog cards only for token administrators', async () => {
  vi.mocked(catalog.loadProcedures).mockResolvedValue({
    rows: [{ ...procedure, description: 'Read weather' }],
    hasMore: false,
  })
  expect(await render('/procedures')).not.toContain(
    'aria-label="Delete weather-outlook"',
  )
  vi.mocked(session).mockResolvedValue({
    username: 'operator',
    canManageAgentTokens: true,
  })
  const html = await render('/procedures')
  expect(html).toContain('aria-label="Delete weather-outlook"')
  expect(html).toContain('<dialog')
  expect(html).toContain('delete its saved secrets')
})
