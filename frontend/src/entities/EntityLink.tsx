import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { EntityHoverCard } from './EntityHoverCard'
import { entityPath, type EntityType } from './entityTypes'

// EntityLink is a link to a record's page that shows the record's hover
// card. to overrides the page (e.g. a filtered list); className styles the
// link as before.
export function EntityLink({ type, id, to, className, children }: {
  type: EntityType
  id: string
  to?: string
  className?: string
  children: ReactNode
}) {
  return (
    <EntityHoverCard type={type} id={id}>
      <Link to={to ?? entityPath(type, id)} className={className}>{children}</Link>
    </EntityHoverCard>
  )
}
