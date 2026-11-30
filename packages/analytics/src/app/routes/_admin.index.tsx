import { createFileRoute } from '@tanstack/react-router'
import { OverviewPage } from '@/pages/overview'
import { loadActivity, loadOverview } from '../api/catalog'

export const Route = createFileRoute('/_admin/')({
  loader: async () => {
    const activity = loadActivity().then(
      (rows) => ({ rows }),
      () => ({ rows: null }),
    )
    return { counts: await loadOverview(), activity }
  },
  component: Overview,
})

function Overview() {
  const { counts, activity } = Route.useLoaderData()
  return <OverviewPage counts={counts} activity={activity} />
}
