import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import type { MessageTemplate } from './types'
import { LANGUAGE_NAME_KEYS } from './languages/templateTexts'
import { workflowPath } from '../workflows/paths'

// WorkflowOverrides names, on an invoice email's template, the workflows
// that send a text of their own instead and in which languages (#409),
// each a link to where that text is edited.
export function WorkflowOverrides({ tpl }: { tpl: MessageTemplate }) {
  const { t } = useTranslation('messages')
  const overrides = tpl.overridden_by ?? []
  if (overrides.length === 0) return null
  return (
    <span className="block text-2xs font-normal text-ink-4">
      {t('templates.overriddenBy')}{' '}
      {overrides.map((o, i) => (
        <span key={o.workflow_id}>
          {i > 0 && ', '}
          <Link to={workflowPath(o.workflow_id)} className="text-accent hover:underline">{o.workflow_name}</Link>
          {' '}({o.languages.map(l => t(`languages.${LANGUAGE_NAME_KEYS[l]}`)).join(', ')})
        </span>
      ))}
    </span>
  )
}
