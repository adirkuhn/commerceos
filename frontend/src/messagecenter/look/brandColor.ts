// A main colour the emails take (#387): #rrggbb and nothing else, the
// same rule the server keeps.
const HEX = /^#[0-9a-fA-F]{6}$/

export function isBrandColor(value: string): boolean {
  return HEX.test(value)
}

// The colour a form may send: empty (the built-in colour) or #rrggbb.
export function isSendableColor(value: string): boolean {
  return value === '' || isBrandColor(value)
}

// The built-in parcel message the email look previews: one with the
// header, a button and the parcel's expected time.
export const LOOK_PREVIEW_DEFAULT = 'shipment_out_for_delivery'
