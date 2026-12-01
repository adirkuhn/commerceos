import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

// Picks option from the search picker (SearchSelect) named label: opens it
// and clicks the option, waiting until the option has loaded.
export async function pickFrom(label: string | RegExp, option: string | RegExp) {
  await userEvent.click(await screen.findByRole('combobox', { name: label }))
  const choice = await waitFor(() => screen.getByRole('option', { name: option }))
  await userEvent.click(choice)
}
