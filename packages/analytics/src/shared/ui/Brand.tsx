import { Layers3 } from 'lucide-react'

export function Brand() {
  return (
    <div className="flex items-center gap-[10px] whitespace-nowrap text-[.97rem] font-[740] tracking-[-.025em]">
      <div className="grid size-[34px] place-items-center rounded-[8px] bg-brand text-brand-ink">
        <Layers3 size={22} strokeWidth={1.75} aria-hidden />
      </div>
      <div>
        Wrapeo <strong className="font-[490] text-muted">Analytics</strong>
      </div>
    </div>
  )
}
