const timestampFormat = new Intl.DateTimeFormat('en-GB', {
  dateStyle: 'medium',
  timeStyle: 'medium',
  timeZone: 'UTC',
})

const dateFormat = new Intl.DateTimeFormat('en-GB', {
  dateStyle: 'medium',
  timeZone: 'UTC',
})
const timeFormat = new Intl.DateTimeFormat('en-GB', {
  timeStyle: 'medium',
  timeZone: 'UTC',
})

export function Timestamp({
  date,
  compact = false,
}: {
  date: Date | null
  compact?: boolean
}) {
  if (!date) return <span className="text-muted">—</span>
  return (
    <time title={date.toISOString()} dateTime={date.toISOString()}>
      {compact ? (
        <>
          {dateFormat.format(date)}
          <span className="timestamp-separator mobile:block mobile:text-muted">
            {timeFormat.format(date)}
          </span>
        </>
      ) : (
        timestampFormat.format(date)
      )}
    </time>
  )
}
