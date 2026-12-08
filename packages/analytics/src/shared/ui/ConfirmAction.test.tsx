// @vitest-environment jsdom

import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, expect, test, vi } from 'vitest'
import { ConfirmAction } from './ConfirmAction'

afterEach(() => {
  vi.unstubAllGlobals()
})

test('asks before performing the action and leaves failures visible for retry', async () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  const action = vi
    .fn<() => Promise<string | null>>()
    .mockResolvedValueOnce('Could not confirm deletion.')
    .mockResolvedValueOnce(null)
  const container = document.createElement('div')
  const view = createRoot(container)
  try {
    await act(async () =>
      view.render(
        <ConfirmAction label="Delete procedure" action={action}>
          Remove from the catalog.
        </ConfirmAction>,
      ),
    )
    const [trigger, cancel, confirm] = container.querySelectorAll('button')
    const dialog = container.querySelector('dialog')
    if (!dialog || !trigger || !cancel || !confirm)
      throw new Error('Missing confirmation controls')
    // jsdom does not implement modal focus management. Exercise the actions on each side of the platform calls.
    dialog.showModal = () => {
      dialog.open = true
    }
    dialog.close = () => {
      dialog.open = false
      dialog.dispatchEvent(new Event('close'))
    }
    await act(async () => trigger.click())
    expect(dialog.open).toBe(true)
    expect(action).not.toHaveBeenCalled()
    await act(async () => cancel.click())
    expect(dialog.open).toBe(false)
    expect(action).not.toHaveBeenCalled()
    await act(async () => trigger.click())
    await act(async () => confirm.click())
    expect(dialog.open).toBe(true)
    expect(container.querySelector('[role=alert]')?.textContent).toBe(
      'Could not confirm deletion.',
    )
    await act(async () => confirm.click())
    expect(dialog.open).toBe(false)
    expect(action).toHaveBeenCalledTimes(2)
  } finally {
    await act(async () => view.unmount())
  }
})
