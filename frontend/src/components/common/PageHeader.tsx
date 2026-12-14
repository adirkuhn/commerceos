import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { ArrowLeft } from 'lucide-react'
import { EntityHoverCard } from '../../entities/EntityHoverCard'
import type { EntityType } from '../../entities/entityTypes'

export const HEADER_BUTTON = 'flex items-center gap-1.5 px-4 py-2 rounded-lg border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover hover:text-ink transition-colors'
export const HEADER_PRIMARY = 'flex items-center gap-1.5 px-4 py-2 rounded-lg bg-accent-solid text-white text-xs font-semibold hover:bg-accent-solid-hover disabled:opacity-50 transition-colors'

interface Props {
  title: ReactNode
  subtitle?: ReactNode
  // entity: the record the way back leads to, for its hover card.
  back?: { to: string; label: string; entity?: { type: EntityType; id: string } }
  actions?: ReactNode
}

// The top bar of a page: a way back, the page title with a
// line under it, and the page's actions on the right.
export function PageHeader({ title, subtitle, back, actions }: Props) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 px-6 py-4 border-b border-line bg-sunken shrink-0">
      <div className="min-w-0">
        {back && (
          <BackLink back={back} />
        )}
        <h1 className="text-xl font-semibold text-ink leading-tight truncate">{title}</h1>
        {subtitle && <p className="mt-0.5 text-xs text-ink-4">{subtitle}</p>}
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2 print:hidden">{actions}</div>}
    </div>
  )
}

function BackLink({ back }: { back: NonNullable<Props['back']> }) {
  const link = (
    <Link to={back.to} className="flex w-fit items-center gap-1 text-2xs font-medium text-ink-4 hover:text-ink-2 transition-colors mb-1">
      <ArrowLeft size={12} /> {back.label}
    </Link>
  )
  return back.entity ? <EntityHoverCard type={back.entity.type} id={back.entity.id} block>{link}</EntityHoverCard> : link
}
