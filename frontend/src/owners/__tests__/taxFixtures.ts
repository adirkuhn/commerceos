import type { TaxParams } from '../types'

// The app's 2025 figures, as the API gives them.
export const params2025: TaxParams = {
  year: 2025, source: 'built_in', self_employed_minor: 247000, starter_minor: 212300, sme_exemption_basis_points: 1270, hours_criterion: 1225,
  kia_min_asset_minor: 45000, sources: ['https://www.belastingdienst.nl/kia-2025'],
  kia: { floor_minor: 290000, rate_basis_points: 2800, rate_to_minor: 7060200, fixed_minor: 1976900, fixed_to_minor: 13074400, phase_out_basis_points: 756, end_minor: 39223000 },
}
