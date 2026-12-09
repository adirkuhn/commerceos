// The browser's own IANA timezone, offered as the shop's when it has none.
// Null when the browser does not say.
export function browserTimeZone(): string | null {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || null
  } catch {
    return null
  }
}
