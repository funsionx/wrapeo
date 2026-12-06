import { type ReactNode, useId, useRef, useState } from 'react'
import { button } from './styles'

export function ConfirmAction({
  label,
  trigger = label,
  triggerLabel,
  triggerClassName = button,
  children,
  action,
}: {
  label: string
  trigger?: ReactNode
  triggerLabel?: string
  triggerClassName?: string
  children: ReactNode
  action: () => Promise<string | null>
}) {
  const titleId = useId()
  const dialog = useRef<HTMLDialogElement>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()

  async function confirm() {
    setBusy(true)
    setError(undefined)
    try {
      const problem = await action()
      if (problem) setError(problem)
      else dialog.current?.close()
    } catch {
      setError('Could not finish the action. Refresh before trying again.')
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <button
        type="button"
        className={triggerClassName}
        aria-label={triggerLabel}
        onClick={() => dialog.current?.showModal()}
      >
        {trigger}
      </button>
      <dialog
        ref={dialog}
        aria-labelledby={titleId}
        className="w-[min(calc(100%_-_2rem),430px)] rounded-[10px] border border-line bg-surface p-6 text-ink shadow-lg backdrop:bg-ink/35"
        onCancel={(event) => {
          if (busy) event.preventDefault()
        }}
        onClose={() => setError(undefined)}
      >
        <h2 id={titleId} className="mb-3">
          {label}?
        </h2>
        <p className="mb-4 text-[.9rem] text-muted">{children}</p>
        {error && (
          <p role="alert" className="mb-4 text-[.86rem] text-failed">
            {error}
          </p>
        )}
        <div className="flex flex-wrap gap-2">
          <button
            type="button"
            className={button}
            disabled={busy}
            onClick={() => dialog.current?.close()}
          >
            Cancel
          </button>
          <button
            type="button"
            className={`${button} bg-failed-bg text-failed hover:bg-failed-bg hover:text-failed disabled:opacity-65`}
            disabled={busy}
            onClick={confirm}
          >
            {busy ? 'Working…' : label}
          </button>
        </div>
      </dialog>
    </>
  )
}
