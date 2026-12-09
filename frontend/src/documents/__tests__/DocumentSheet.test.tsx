// @vitest-environment jsdom
import { render, screen, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { DocumentLayout, MetaRow, RailSection, Sheet, SheetHead, SheetTotals, TotalRow } from '../DocumentSheet'

describe('DocumentSheet', () => {
  it('puts the document on a sheet and the rest in the rail', () => {
    render(
      <DocumentLayout
        sheet={<Sheet label="Quote"><SheetHead recipient={<p>Jan Voorbeeld</p>} meta={<MetaRow label="Number" htmlFor="n"><input id="n" /></MetaRow>} />
          <SheetTotals><TotalRow label="Total" grand testId="total">€10.00</TotalRow></SheetTotals></Sheet>}
        rail={<RailSection title="Margin"><p>€2.00</p></RailSection>} />,
    )

    const sheet = screen.getByRole('article', { name: 'Quote' })
    expect(within(sheet).getByText('Jan Voorbeeld')).toBeInTheDocument()
    expect(within(sheet).getByLabelText('Number')).toBeInTheDocument()
    expect(within(sheet).getByTestId('total')).toHaveTextContent('€10.00')
    expect(within(screen.getByRole('complementary')).getByRole('region', { name: 'Margin' })).toHaveTextContent('€2.00')
  })

  it('heads the sheet like the printed page: sender, address, title, then the facts in a row', () => {
    render(
      <Sheet label="Invoice">
        <SheetHead sender={<p>Example Shop B.V.</p>} recipient={<p>Jan Voorbeeld</p>} title="Invoice 2026-0001"
          meta={<><MetaRow label="Invoice date">27-11-2026</MetaRow><MetaRow label="Due date">11-12-2026</MetaRow></>} />
      </Sheet>,
    )

    const sheet = screen.getByRole('article', { name: 'Invoice' })
    expect(within(sheet).getByRole('heading', { name: 'Invoice 2026-0001' })).toBeInTheDocument()
    expect(within(sheet).getByText('Example Shop B.V.')).toBeInTheDocument()
    expect(within(sheet).getAllByRole('term').map(el => el.textContent)).toEqual(['Invoice date', 'Due date'])
    expect(within(sheet).getAllByRole('definition').map(el => el.textContent)).toEqual(['27-11-2026', '11-12-2026'])
  })

  it('puts the total on a tinted band', () => {
    render(<SheetTotals><TotalRow label="Total" grand testId="total">€10.00</TotalRow></SheetTotals>)

    expect(screen.getByTestId('total').closest('[data-band]')).not.toBeNull()
  })
})
