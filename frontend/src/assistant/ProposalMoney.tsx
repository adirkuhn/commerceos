import { useTranslation } from 'react-i18next'
import { Money } from '../format/amountVisibility'
import { INTL_LOCALE, resolveLocale } from '../i18n/locale'

// An amount on a proposal, written the way the screen's language writes
// it (pt-BR "€ 9,99", nl "€ 9,99", en "€9.99") -- the assistant replies in
// that language, so its card must match.
export function ProposalMoney({ minor, currency }: { minor: number; currency: string }) {
  const { i18n } = useTranslation()
  return <Money minor={minor} currency={currency} locale={INTL_LOCALE[resolveLocale(i18n.language)]} />
}
