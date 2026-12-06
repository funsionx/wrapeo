// @vitest-environment jsdom

import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, expect, test, vi } from 'vitest'
import { SecretSetupInvitation } from '@/features/manage-procedure-secrets'
import { ProcedureSecretsPage } from './ProcedureSecretsPage'

const invitation = `wei_${'x'.repeat(42)}A`
const version = '20000000-0000-0000-0000-000000000001'
const expires_at = '2099-12-01T12:00:00Z'

afterEach(() => {
  vi.unstubAllGlobals()
})

test('removes the invitation from the address bar and only sends it on explicit form submission', async () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  window.history.replaceState(
    null,
    '',
    `/procedure-secrets?slug=activity#${invitation}`,
  )
  const container = document.createElement('div')
  const view = createRoot(container)
  try {
    await act(async () =>
      view.render(
        <ProcedureSecretsPage
          state={{ needsInvitation: true }}
          slug="activity"
        />,
      ),
    )
    expect(window.location.hash).toBe('')
    expect(container.innerHTML).not.toContain(invitation)
    const form = container.querySelector('form')
    expect(form?.method).toBe('post')
    expect(form?.action).toBe(`${window.location.origin}/procedure-secrets`)
    if (!form) throw new Error('Missing invitation form')
    expect(new FormData(form).get('invitation')).toBe('')
    await act(async () =>
      form.dispatchEvent(
        new Event('submit', { bubbles: true, cancelable: true }),
      ),
    )
    expect(Object.fromEntries(new FormData(form))).toEqual({
      intent: 'accept',
      slug: 'activity',
      invitation,
    })
  } finally {
    await act(async () => view.unmount())
    window.history.replaceState(null, '', '/')
  }
})

test('creates a prefilled setup link only after the administrator requests it and clears it when done', async () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  const fetch = vi
    .fn<typeof globalThis.fetch>()
    .mockResolvedValueOnce(
      Response.json({ error: 'grant-required' }, { status: 403 }),
    )
    .mockResolvedValueOnce(
      Response.json(
        { invitation, expires_at, version_id: version },
        { status: 201 },
      ),
    )
  vi.stubGlobal('fetch', fetch)
  const container = document.createElement('div')
  const view = createRoot(container)
  try {
    await act(async () =>
      view.render(
        <SecretSetupInvitation
          tokenId="10000000-0000-0000-0000-000000000001"
          slug="activity"
          version={version}
        />,
      ),
    )
    const button = (label: string) =>
      [...container.querySelectorAll('button')].find(
        (item) => item.textContent?.trim() === label,
      )
    await act(async () => button('Invite for secret setup')?.click())
    expect(fetch).not.toHaveBeenCalled()
    const form = container.querySelector('form')
    if (!form) throw new Error('Missing invitation form')
    await act(async () =>
      form.dispatchEvent(
        new Event('submit', { bubbles: true, cancelable: true }),
      ),
    )
    expect(fetch).toHaveBeenLastCalledWith(
      '/api/secret-administration',
      expect.objectContaining({
        method: 'POST',
        body: JSON.stringify({
          intent: 'invite',
          agent_token_id: '10000000-0000-0000-0000-000000000001',
          procedure_slug: 'activity',
          version_id: version,
        }),
      }),
    )
    expect(container.querySelector('[role=alert]')?.textContent).toContain(
      'Grant this token access to the selected version',
    )
    expect(container.querySelector('a')?.getAttribute('href')).toBe(
      '/procedures?q=activity',
    )
    expect(container.querySelector('input[readonly]')).toBeNull()
    await act(async () =>
      form.dispatchEvent(
        new Event('submit', { bubbles: true, cancelable: true }),
      ),
    )
    expect(
      container.querySelector<HTMLInputElement>('input[readonly]')?.value,
    ).toBe(
      `${window.location.origin}/procedure-secrets?slug=activity&version=${version}#${invitation}`,
    )
    await act(async () => button('Done')?.click())
    expect(container.innerHTML).not.toContain(invitation)
  } finally {
    await act(async () => view.unmount())
  }
})
