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

// The sheet's head, laid out like the printed page: the shop's details in
// a column at the top right, the customer's address lower on the left
// (where a window envelope shows it), the title, then the document's facts
// in a row under a heavy rule, each label above its value.
export function SheetHead({ sender, recipient, title, meta }: { sender?: ReactNode; recipient: ReactNode; title?: ReactNode; meta: ReactNode }) {
  return (
    <div className="space-y-6">
      <div className="grid gap-6 sm:grid-cols-[minmax(0,1fr)_15rem]">
        {sender && <div className="min-w-0 sm:order-2">{sender}</div>}
        <div className={clsx('min-w-0 sm:order-1', sender && 'sm:pt-16')}>{recipient}</div>
      </div>
      {title && <h2 className="text-2xl font-bold tracking-tight text-ink">{title}</h2>}
      <dl className="grid grid-cols-2 sm:grid-cols-4 gap-y-2 border-t-2 border-ink border-b border-b-line py-2">{meta}</dl>
    </div>
  )
}

// One fact under the title: its label above, its value (or field) below.
export function MetaRow({ label, htmlFor, children }: { label: string; htmlFor?: string; children: ReactNode }) {
  return (
    <div className="min-w-0 px-3 sm:border-l sm:border-line sm:[&:nth-child(4n+1)]:border-l-0 sm:[&:nth-child(4n+1)]:pl-0 [&:nth-child(2n+1)]:pl-0 sm:[&:nth-child(2n+1)]:pl-3">
      <dt className="text-2xs text-ink-4">{htmlFor ? <label htmlFor={htmlFor}>{label}</label> : label}</dt>
      <dd className="min-w-0 text-sm">{children}</dd>
    </div>
  )
}

// A small caption over a block on the sheet ("Bill to", "Quote for").
export function SheetCaption({ children }: { children: ReactNode }) {
  return <p className="text-2xs font-medium caps-label text-ink-4 mb-1.5">{children}</p>
}

// A field written on the paper: no box until hovered or focused.
export const paperInput = 'w-full bg-transparent rounded px-1.5 py-1 -mx-1.5 text-ink placeholder-ink-4 border border-transparent hover:border-line focus:border-line focus:bg-raised outline-none focus:ring-1 focus:ring-focus'

// The lines of the sheet, laid out as an invoice's: what, quantity, unit
// price, VAT, amount and remove. On a phone a line stacks: what; quantity,
// price, amount; then VAT.
export const lineGrid = 'grid grid-cols-[5rem_minmax(0,1fr)_minmax(0,1fr)_2rem] sm:grid-cols-[minmax(0,1fr)_5rem_7rem_9rem_7rem_2rem] gap-x-2 gap-y-1 items-start'

// A number or choice typed on a line: no box until hovered or focused.
export const paperCell = 'w-full px-2 py-1.5 text-sm rounded-md bg-transparent border border-transparent hover:border-line focus:border-line focus:bg-raised outline-none focus:ring-1 focus:ring-focus'

// Where a line's VAT goes: its own column, under the line on a phone.
export const vatCell = 'col-span-4 order-last sm:col-span-1 sm:order-none'

export function LinesHeader({ product, quantity, unitPrice, vat, amount }: { product: string; quantity: string; unitPrice: string; vat: string; amount: string }) {
  return (
    <div aria-hidden data-testid="lines-header" className={clsx(lineGrid, 'hidden sm:grid pb-2 border-b-2 border-ink text-2xs font-semibold text-ink')}>
      <span>{product}</span>
      <span className="text-right">{quantity}</span>
      <span className="text-right">{unitPrice}</span>
      <span>{vat}</span>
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
  if (grand) {
    // The total stands on a band tinted with the accent, as on paper.
    return (
      <div data-band className="col-span-2 grid grid-cols-subgrid items-center mt-1 rounded-sm bg-accent/10 px-3 py-2 -mx-3 font-semibold text-ink">
        <dt>{label}</dt>
        <dd data-testid={testId} className="text-right tabular-nums">{children}</dd>
      </div>
    )
  }
  return (
    <>
      <dt className="text-ink-3">{label}</dt>
      <dd data-testid={testId} className="text-right tabular-nums text-ink-2">{children}</dd>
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
