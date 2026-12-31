import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { TEMPLATES_PATH } from '../messagecenter/messageCenterPaths'

// MessageCenterNote says, beside a workflow's email texts, that while they
// are the standard ones the email goes with the Message Center's template
// (#409), and links to where that is edited.
export function MessageCenterNote() {
  const { t } = useTranslation('workflows')
  return (
    <p className="text-2xs text-ink-4">
      {t('email.messageCenter')}{' '}
      <Link to={TEMPLATES_PATH} className="text-accent hover:underline">{t('email.messageCenterLink')}</Link>
    </p>
  )
}
