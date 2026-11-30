const buttonBase =
  'inline-flex min-h-[41px] items-center gap-[.44rem] rounded-[6px] border px-[.78rem] py-[.47rem] text-[.84rem] font-[640] whitespace-nowrap no-underline'

export const monospace = 'font-mono text-[.85rem]'
export const mutedMonospace = 'font-mono text-[.85rem] text-muted'
export const textLink =
  'inline-flex items-center gap-[.42rem] text-[.86rem]/[1.35] font-[630]'
export const rowLink =
  'inline-flex max-w-full items-center gap-[.42rem] leading-[1.35] font-[635] text-row-link hover:text-accent-hover wrap-anywhere [&>svg]:opacity-[.69]'
export const monospaceRowLink = `${rowLink} ${monospace}`
export const button = `${buttonBase} justify-center border-strong-line bg-surface text-accent hover:text-accent-hover hover:bg-button-hover active:translate-y-px cursor-pointer`
export const primaryButton = `${buttonBase} border-accent bg-accent text-white hover:bg-accent-hover hover:text-white active:translate-y-px cursor-pointer`
export const disabledButton = `${buttonBase} cursor-default justify-center border-line bg-transparent text-muted`
export const filterForm =
  'mb-[22px] flex flex-wrap items-end gap-[.7rem] [&>label:first-child]:w-[min(100%,340px)]'
export const sectionHeading =
  'mb-[15px] flex items-center justify-between gap-4 [&>h2]:flex [&>h2]:items-center [&>h2]:gap-[9px] [&>h2>svg]:text-accent'
export const metadata =
  'mb-[30px] grid grid-cols-[repeat(2,minmax(0,1fr))] border-y border-line narrow:grid-cols-[minmax(0,1fr)] [&>div]:min-w-0 [&>div]:border-b [&>div]:border-line [&>div]:py-[.85rem] [&>div]:pr-4 mobile:[&>div]:pr-[.55rem] [&>div:last-child]:border-b-0 [&>div:nth-last-child(2):nth-child(odd)]:border-b-0 narrow:[&>div:nth-last-child(2):nth-child(odd)]:border-b [&_dd]:mt-[.2rem] [&_dd]:wrap-anywhere [&_dt]:text-[.78rem] [&_dt]:font-[580] [&_dt]:text-muted'
