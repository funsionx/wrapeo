import { useRouter } from '@tanstack/react-router'
import { CircleAlert } from 'lucide-react'
import type { AgentTokenPage } from '@/features/manage-agent-tokens'
import { Empty } from '@/shared/ui/Empty'
import { PageHeading } from '@/shared/ui/PageHeading'
import { button } from '@/shared/ui/styles'
import { AgentTokenList } from './AgentTokenList'
import { IssueToken } from './IssueToken'

export function AgentTokensPage({
  cursor,
  procedure,
  version,
  result,
}: {
  cursor: string
  procedure: string
  version: string
  result: { data: AgentTokenPage } | { error: string }
}) {
  const router = useRouter()
  function refresh() {
    void router.invalidate()
  }

  return (
    <>
      <PageHeading title="Agent tokens">
        Grant an agent time-limited access to Wrapeo Core.
      </PageHeading>
      <div className="grid gap-8">
        <IssueToken onIssued={refresh} />
        {'data' in result ? (
          <AgentTokenList
            data={result.data}
            cursor={cursor}
            procedure={procedure}
            version={version}
          />
        ) : (
          <section aria-label="Issued tokens">
            <Empty title="Could not load agent tokens" icon={CircleAlert}>
              Check the Core connection and try again.
            </Empty>
            <button
              type="button"
              className={`${button} mt-3`}
              onClick={refresh}
            >
              Try again
            </button>
          </section>
        )}
      </div>
    </>
  )
}
