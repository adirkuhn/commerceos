// Document layouts (backend/api/layouts/openapi.yaml).

export type LayoutStyle = 'classic' | 'modern' | 'compact'
export type LayoutFont = 'sans' | 'serif'
export type LayoutSide = 'left' | 'right'

export interface LayoutLogo {
  content_type: 'image/png' | 'image/jpeg'
  // Base64.
  data: string
}

export interface LayoutInput {
  name: string
  style: LayoutStyle
  accent_color: string
  font: LayoutFont
  logo_side: LayoutSide
  address_side: LayoutSide
  footer: string
  logo: LayoutLogo | null
}

export interface Layout extends LayoutInput {
  id: string
  is_default: boolean
  created_at: string
  updated_at: string
}
