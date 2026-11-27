import clsx from 'clsx'
import type { ReactNode } from 'react'

// The document editor's frame: the sheet -- the quote or order as the
// customer gets it, edited in place -- and beside it the rail with what is
// not printed (stock, margins, warehouse...). On a phone the rail follows
// the sheet.
// Without a rail the sheet takes the width.
export function DocumentLayout({ notices, sheet, rail }: { notices?: ReactNode; sheet: ReactNode; rail?: ReactNode }) {
  return (
    <div className={clsx('mx-auto p-4 sm:p-6 grid gap-5 items-start', rail ? 'max-w-6xl lg:grid-cols-[minmax(0,1fr)_18rem]' : 'max-w-4xl')}>
      <div className="space-y-3 min-w-0">
        {notices}
        {sheet}
      </div>
      {rail && <aside className="space-y-4 lg:sticky lg:top-0">{rail}</aside>}
    </div>
  )
}

// The page itself: white, with a margin like paper.
export function Sheet({ label, children }: { label: string; children: ReactNode }) {
  return (
    <article aria-label={label} className="rounded-sm bg-surface shadow-sm ring-1 ring-line px-4 py-6 sm:px-10 sm:py-10 space-y-8 text-ink">
      {children}
    </article>
  )
}

// The sheet's head: who it is for (left) and its number and dates (right).
export function SheetHead({ recipient, meta }: { recipient: ReactNode; meta: ReactNode }) {
  return (
    <div className="grid gap-6 sm:grid-cols-[minmax(0,1fr)_14rem]">
      <div className="min-w-0">{recipient}</div>
      <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1.5 text-xs self-start">{meta}</dl>
    </div>
  )
}

export function MetaRow({ label, htmlFor, children }: { label: string; htmlFor?: string; children: ReactNode }) {
  return (
    <>
      <dt className="text-ink-4 py-1">{htmlFor ? <label htmlFor={htmlFor}>{label}</label> : label}</dt>
      <dd className="min-w-0 text-right">{children}</dd>
    </>
  )
}

// A small caption over a block on the sheet ("Bill to", "Quote for").
export function SheetCaption({ children }: { children: ReactNode }) {
  return <p className="text-2xs font-medium caps-label text-ink-4 mb-1.5">{children}</p>
}

// A field written on the paper: no box until hovered or focused.
export const paperInput = 'w-full bg-transparent rounded px-1.5 py-1 -mx-1.5 text-ink placeholder-ink-4 border border-transparent hover:border-line focus:border-line focus:bg-raised outline-none focus:ring-1 focus:ring-focus'

// The lines of the sheet: a header row on wide screens; each line stacks
// on a phone. Columns: what, quantity, unit price, amount, remove.
export const lineGrid = 'grid grid-cols-[minmax(0,1fr)_auto] sm:grid-cols-[minmax(0,1fr)_5.5rem_7.5rem_7rem_2rem] gap-x-3 gap-y-1 items-start'

export function LinesHeader({ product, quantity, unitPrice, amount }: { product: string; quantity: string; unitPrice: string; amount: string }) {
  return (
    <div aria-hidden className={clsx(lineGrid, 'hidden sm:grid pb-2 border-b border-line text-2xs font-medium caps-label text-ink-4')}>
      <span>{product}</span>
      <span className="text-right">{quantity}</span>
      <span className="text-right">{unitPrice}</span>
      <span className="text-right">{amount}</span>
      <span />
    </div>
  )
}

// Totals under the lines, right-aligned like on paper.
export function SheetTotals({ children }: { children: ReactNode }) {
  return <dl className="ml-auto w-full max-w-xs grid grid-cols-[minmax(0,1fr)_auto] gap-x-6 gap-y-1.5 text-sm items-center">{children}</dl>
}

export function TotalRow({ label, children, grand, testId }: { label: ReactNode; children: ReactNode; grand?: boolean; testId?: string }) {
  return (
    <>
      <dt className={clsx(grand ? 'pt-2 border-t border-line font-semibold text-ink' : 'text-ink-3')}>{label}</dt>
      <dd data-testid={testId} className={clsx('text-right tabular-nums', grand ? 'pt-2 border-t border-line font-semibold text-ink' : 'text-ink-2')}>{children}</dd>
    </>
  )
}

// A block of the rail: what the shop sees but the customer does not.
export function RailSection({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section aria-label={title} className="rounded-xl border border-line bg-surface p-4 space-y-3">
      <h2 className="text-xs font-semibold text-ink">{title}</h2>
      {children}
    </section>
  )
}
