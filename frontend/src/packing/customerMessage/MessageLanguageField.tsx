import { useTranslation } from 'react-i18next'
import type { MessageLanguage } from '../../scanner/types'
import type { MessageBlockAppearance } from './PackingCustomerMessageBlock'
import { MESSAGE_LANGUAGES, type PackingCustomerMessage } from './usePackingCustomerMessage'

const NAME_KEYS = { en: 'customerMessage.languages.en', nl: 'customerMessage.languages.nl', 'pt-BR': 'customerMessage.languages.ptBR' } as const

// MessageLanguageField is the message's language on the review screen
// (#297 part 4): the customer's (else the order's, else the shop's) until
// staff picks another, which can be remembered for the customer. Says so
// when the template has no words in it and the message goes in the
// shop's language.
export function MessageLanguageField({ message, appearance: a }: { message: PackingCustomerMessage; appearance: MessageBlockAppearance }) {
  const { t } = useTranslation('packing')
  const m = message.preview?.message
  const written = (MESSAGE_LANGUAGES as readonly string[]).includes(m?.language ?? '') ? (m?.language as MessageLanguage) : ''
  return (
    <div className="space-y-1">
      <label className="flex items-center gap-2">
        <span className={a.muted}>{t('customerMessage.language')}</span>
        <select value={message.language} onChange={e => message.setLanguage(e.target.value as MessageLanguage)} className={a.input}>
          {message.language === '' && <option value="">—</option>}
          {MESSAGE_LANGUAGES.map(l => <option key={l} value={l}>{t(NAME_KEYS[l])}</option>)}
        </select>
      </label>
      {written && message.language && written !== message.language && (
        <p className={a.warning}>{t('customerMessage.languageMissing', { language: t(NAME_KEYS[message.language]), written: t(NAME_KEYS[written]) })}</p>
      )}
      {message.languageChosen && (
        <label className="flex items-center gap-2">
          <input type="checkbox" checked={message.remember} onChange={e => message.setRemember(e.target.checked)} className="w-5 h-5 shrink-0" />
          <span className={a.text}>{t('customerMessage.rememberLanguage')}</span>
        </label>
      )}
    </div>
  )
}
