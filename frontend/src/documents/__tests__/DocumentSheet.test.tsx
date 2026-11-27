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
})
