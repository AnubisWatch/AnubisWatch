import type { ReactNode } from 'react'

interface PageHeaderProps {
  /** Plain name of the page, the same as in the sidebar. */
  title: string
  /** Its Egyptian name, shown small above the title. */
  lore?: string
  description: string
  /** Buttons on the right. */
  children?: ReactNode
}

export function PageHeader({ title, lore, description, children }: PageHeaderProps) {
  return (
    <div className="flex flex-wrap items-end justify-between gap-4">
      <div className="min-w-0">
        {lore && (
          <p className="text-xs font-cinzel uppercase tracking-[0.18em] text-[#D4AF37]/70">{lore}</p>
        )}
        <h1 className="text-3xl font-cinzel font-bold gradient-gold-shine tracking-wide">{title}</h1>
        <p className="mt-1 text-sm text-gray-400">{description}</p>
      </div>
      {children && <div className="flex items-center gap-3">{children}</div>}
    </div>
  )
}
