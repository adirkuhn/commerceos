import { useCallback, useEffect, useState } from 'react'
import { Pencil, Plus, Star, Trash2 } from 'lucide-react'
import { useNavigate } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { apiErrorText } from '../api/apiErrorText'
import { useConfirm } from '../components/common/useConfirm'
import { deleteWorkflow, listWorkflows, setDefaultWorkflow } from './api'
import { WorkflowEditor } from './WorkflowEditor'
import { WORKFLOWS_PATH, workflowPath } from './paths'
import type { Workflow } from './types'

// Settings > Workflows: how the shop invoices -- each workflow's payment
// term and the payment text under its invoices. One is the default; a
// customer or an invoice can follow another. workflowId ("new" or an id,
// from the URL) opens one in its editor.
export function WorkflowsSection({ workflowId }: { workflowId?: string }) {
  const { t } = useTranslation('workflows')
  const { token } = useAuth()
  const navigate = useNavigate()
  const { confirm, confirmDialog } = useConfirm()
  const [list, setList] = useState<Workflow[] | null>(null)
  const [error, setError] = useState('')

  const load = useCallback(() => {
    listWorkflows(token ?? '').then(setList).catch(e => setError(apiErrorText(e) ?? t('loadFailed')))
  }, [token, t])
  useEffect(() => { load() }, [load])

  async function run(action: () => Promise<unknown>, failed: string) {
    setError('')
    try {
      await action()
      load()
    } catch (e) {
      setError(apiErrorText(e) ?? failed)
    }
  }

  async function remove(w: Workflow) {
    if (!(await confirm({ title: t('deleteTitle', { name: w.name }), message: t('deleteMessage'), confirmLabel: t('delete'), destructive: true }))) return
    await run(() => deleteWorkflow(token ?? '', w.id), t('deleteFailed'))
  }

  if (workflowId) {
    const standard = list?.find(w => w.is_default) ?? list?.[0]
    const editing = workflowId === 'new' ? null : list?.find(w => w.id === workflowId)
    if (list === null || !standard) return error ? <p role="alert" className="text-xs text-danger">{error}</p> : null
    if (workflowId !== 'new' && !editing) return <p role="alert" className="text-xs text-danger">{t('notFound')}</p>
    return (
      <WorkflowEditor token={token ?? ''} workflow={editing ?? null} standardTexts={standard.standard_payment_texts}
        standardReminders={{ subjects: standard.standard_reminder_subjects ?? {}, texts: standard.standard_reminder_texts ?? {} }}
        standardEmail={{ subjects: standard.standard_email_subjects ?? {}, texts: standard.standard_email_texts ?? {} }}
        standardPaidTexts={standard.standard_paid_payment_texts ?? {}}
        standardPaidEmail={{ subjects: standard.standard_paid_email_subjects ?? {}, texts: standard.standard_paid_email_texts ?? {} }}
        standardQuoteEmail={{ subjects: standard.standard_quote_email_subjects ?? {}, texts: standard.standard_quote_email_texts ?? {} }}
        onSaved={() => { load(); navigate(WORKFLOWS_PATH) }} onBack={() => navigate(WORKFLOWS_PATH)} />
    )
  }

  return (
    <div className="max-w-3xl space-y-6">
      {confirmDialog}
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 className="text-base font-semibold text-ink">{t('title')}</h2>
          <p className="text-xs text-ink-3">{t('intro')}</p>
        </div>
        <button type="button" onClick={() => navigate(workflowPath('new'))}
          className="flex items-center gap-1.5 px-3 py-2 rounded-lg bg-accent-solid text-white text-xs font-semibold hover:bg-accent-solid-hover">
          <Plus size={13} /> {t('new')}
        </button>
      </div>
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      {list && (
        <ul className="space-y-2">
          {list.map(w => (
            <li key={w.id} data-testid={`workflow-${w.id}`} className="flex flex-wrap items-center gap-3 rounded-xl border border-line bg-surface px-4 py-3">
              <div className="flex-1 min-w-0">
                <p className="text-sm font-medium text-ink truncate flex items-center gap-2">
                  {w.name}
                  {w.is_default && <span className="px-1.5 py-0.5 rounded-md bg-accent/10 text-accent text-2xs font-semibold">{t('default')}</span>}
                </p>
                <p className="text-2xs text-ink-4">
                  {t('term', { count: w.payment_term_days })} · <span className="font-mono">{t('numbered', { format: w.number_format, interpolation: { escapeValue: false } })}</span>
                </p>
              </div>
              {!w.is_default && (
                <button type="button" onClick={() => run(() => setDefaultWorkflow(token ?? '', w.id), t('saveFailed'))}
                  aria-label={t('makeDefaultNamed', { name: w.name })}
                  className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg border border-line text-xs font-medium text-ink-2 hover:bg-hover">
                  <Star size={12} /> {t('makeDefault')}
                </button>
              )}
              <button type="button" onClick={() => navigate(workflowPath(w.id))} aria-label={t('editNamed', { name: w.name })}
                className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg border border-line text-xs font-medium text-ink-2 hover:bg-hover">
                <Pencil size={12} /> {t('edit')}
              </button>
              {!w.is_default && (
                <button type="button" onClick={() => remove(w)} aria-label={t('deleteNamed', { name: w.name })} title={t('delete')}
                  className="p-1.5 rounded-lg text-ink-3 hover:text-danger hover:bg-hover"><Trash2 size={13} /></button>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
