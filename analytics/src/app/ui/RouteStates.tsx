import { Link, useRouter } from '@tanstack/react-router'
import { CircleAlert } from 'lucide-react'
import { Empty } from '@/shared/ui/Empty'
import { button } from '@/shared/ui/styles'

export function RouteError({ reset }: { reset: () => void }) {
  const router = useRouter()
  return (
    <section className="mx-auto my-[28px] max-w-[690px] p-4" role="alert">
      <Empty title="Analytics could not load this page" icon={CircleAlert}>
        Try again. If the problem persists, check the Analytics service and
        database connection.
      </Empty>
      <button
        type="button"
        className={`${button} mt-[.8rem]`}
        onClick={() => {
          void router.invalidate()
          reset()
        }}
      >
        Try again
      </button>
    </section>
  )
}

export function RecordMissing() {
  return (
    <section className="mx-auto my-[28px] max-w-[690px] p-4">
      <Empty title="Record unavailable" icon={CircleAlert}>
        Check the address or find the record from Analytics.
      </Empty>
      <Link className={`${button} mt-[.8rem]`} to="/">
        Go to overview
      </Link>
    </section>
  )
}
