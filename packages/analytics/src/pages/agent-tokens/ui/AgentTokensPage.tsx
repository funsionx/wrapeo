import { useRouter } from '@tanstack/react-router'
import { CircleAlert } from 'lucide-react'
import { useState } from 'react'
import {
  type AgentTokenPage,
  clearRevokedTokens,
} from '@/features/manage-agent-tokens'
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
  const [announcement, setAnnouncement] = useState('')
  const pageKey = `${cursor}/${procedure}/${version}`
  async function clearRevoked() {
    const result = await clearRevokedTokens()
    if ('error' in result) return result.error
    const { removed } = result.data
    setAnnouncement(
      removed
        ? `Cleared ${removed} revoked ${removed === 1 ? 'token' : 'tokens'}.`
        : 'No revoked tokens to clear.',
    )
    if (cursor) {
      await router.navigate({
        to: '/agent-tokens',
        search: { procedure, version },
        replace: true,
      })
    } else {
      await router.invalidate()
    }
    return null
  }

  function refresh() {
    void router.invalidate()
  }

  return (
    <>
      <PageHeading title="Agent tokens">
        Grant an agent time-limited access to Wrapeo Core.
      </PageHeading>
      <div className="grid gap-8">
        <IssueToken key={pageKey} onIssued={refresh} />
        {'data' in result ? (
          <AgentTokenList
            key={pageKey}
            data={result.data}
            cursor={cursor}
            procedure={procedure}
            version={version}
            onClear={clearRevoked}
            announcement={announcement}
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
