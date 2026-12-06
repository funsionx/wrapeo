import { Trash2 } from 'lucide-react'
import { ConfirmAction } from '@/shared/ui/ConfirmAction'
import { removeProcedure } from '../api/mutations'

export function ArchiveProcedure({
  id,
  slug,
  iconOnly = false,
  onArchived,
}: {
  id: string
  slug: string
  iconOnly?: boolean
  onArchived: () => Promise<unknown>
}) {
  async function archive() {
    const error = await removeProcedure(id)
    if (!error) await onArchived()
    return error
  }

  return (
    <ConfirmAction
      label="Delete procedure"
      triggerLabel={`Delete ${slug}`}
      trigger={iconOnly ? <Trash2 size={16} aria-hidden /> : undefined}
      triggerClassName={
        iconOnly
          ? 'inline-grid size-[41px] shrink-0 cursor-pointer place-items-center rounded-[6px] border border-line bg-surface text-muted hover:bg-failed-bg hover:text-failed'
          : undefined
      }
      action={archive}
    >
      Remove {slug} from the catalog and delete its saved secrets. You can
      inspect previous runs in Runs. The slug stays reserved.
    </ConfirmAction>
  )
}
