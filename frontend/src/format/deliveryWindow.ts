import type { DeliveryWindow } from '../shipping/types'

export interface DeliveryWindowParts {
  date: string
  from: string
  until: string
}

function formatter(locale: string, zone: string, options: Intl.DateTimeFormatOptions): Intl.DateTimeFormat {
  try {
    return new Intl.DateTimeFormat(locale, { ...options, timeZone: zone })
  } catch {
    return new Intl.DateTimeFormat(locale, options)
  }
}

// deliveryWindowParts is when the carrier expects a parcel (#387), written
// in locale and in the window's own time zone (the delivery address's) --
// on purpose not the tenant's Localization zone, as the customer's
// messages say it:
// its day, and the times it starts and ends (24-hour clock).
export function deliveryWindowParts(w: DeliveryWindow, language: string): DeliveryWindowParts {
  // English reads day before month, as the customer's messages do.
  const locale = language === 'en' ? 'en-GB' : language
  const day = formatter(locale, w.time_zone, { weekday: 'long', day: 'numeric', month: 'long' })
  const time = formatter(locale, w.time_zone, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })
  return {
    date: day.format(new Date(w.start)),
    from: time.format(new Date(w.start)),
    until: time.format(new Date(w.end)),
  }
}
