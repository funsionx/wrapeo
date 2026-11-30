export function PendingPage({ label = 'Loading records' }: { label?: string }) {
  return (
    <div
      className="grid gap-[.6rem] rounded-[8px] border border-line p-4 text-muted"
      role="status"
    >
      <span>{label}…</span>
      <div className="h-[1.45rem] rounded-[4px] bg-pending" />
      <div className="h-[1.45rem] w-[72%] rounded-[4px] bg-pending" />
      <div className="h-[1.45rem] rounded-[4px] bg-pending" />
    </div>
  )
}
