import { describe, it, expect } from 'vitest'
import enPromotions from '../../i18n/locales/en/promotions.json'
import ptPromotions from '../../i18n/locales/pt-BR/promotions.json'
import nlPromotions from '../../i18n/locales/nl/promotions.json'
import enEntities from '../../i18n/locales/en/entities.json'
import ptEntities from '../../i18n/locales/pt-BR/entities.json'
import nlEntities from '../../i18n/locales/nl/entities.json'

// "Valor fixo" vs "Preço fixo" read alike, and a sale price got typed as an
// amount off (#285): the labels say which one sets the price itself.
const want = {
  en: { percentage: '% off', fixed_amount: 'Amount off', fixed_price: 'Sale price' },
  'pt-BR': { percentage: '% de desconto', fixed_amount: 'Desconto em € (tira do preço)', fixed_price: 'Preço promocional (novo preço)' },
  nl: { percentage: '% korting', fixed_amount: 'Bedrag korting', fixed_price: 'Actieprijs' },
}

const locales = {
  en: { promotions: enPromotions, entities: enEntities },
  'pt-BR': { promotions: ptPromotions, entities: ptEntities },
  nl: { promotions: nlPromotions, entities: nlEntities },
}

describe('promotion type labels', () => {
  for (const [locale, files] of Object.entries(locales)) {
    const labels = want[locale as keyof typeof want]
    it(`${locale}: the form, the list and the hover card say the same`, () => {
      expect(files.promotions.type).toEqual(labels)
      for (const [type, label] of Object.entries(labels)) {
        expect(files.entities.terms[type as keyof typeof labels]).toBe(label)
      }
    })
  }
})
