import clsx from 'clsx'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Plus, Search, Warehouse as WarehouseIcon, Trash2, Edit3, ArrowLeft } from 'lucide-react'
import { useAuth } from '../auth/AuthContext'
import { useCanWrite } from '../auth/useCanWrite'
import { actionRules } from '../auth/actionRules'
import Pagination from '../components/common/Pagination'
import { useRoutedEditor, NEW_RECORD } from '../routing/useRoutedEditor'
import { WAREHOUSES_PATH } from '../inventory/warehousePaths'
import { useQueryPage, useQueryString } from '../routing/useQueryState'
import { RecordLoading, RecordNotFound } from '../components/common/RecordStatus'
import { useWarehouses } from '../inventory/hooks/useWarehouses'
import type { Warehouse, WarehouseInput } from '../inventory/types'
import { useConfirm } from '../components/common/useConfirm'
import { apiErrorText } from '../api/apiErrorText'
import { LIST_TOOLBAR, LIST_TOOLBAR_ACTION, LIST_TOOLBAR_INLINE, LIST_TOOLBAR_LEAD, LIST_TOOLBAR_ROW } from '../components/common/listToolbar'

const PAGE_SIZE = 20

export default function Warehouses() {
  const { confirm, confirmDialog } = useConfirm()
  const { token } = useAuth()
  // The role guard's rules for these actions (backend route_access.go).
  const canAdd = useCanWrite(actionRules('warehouses.create'))
  const canDelete = useCanWrite(actionRules('warehouses.delete'))
  const { t } = useTranslation(['warehouses', 'common'])
  const { warehouses, loading, error, create, update, remove } = useWarehouses(token ?? '')

  // Search, page and the open editor (/warehouses/new, /warehouses/:id) live in the
  // URL -- refresh and Back keep the user in place.
  const [searchParam, setSearch] = useQueryString('q', { resets: ['page'] })
  const search = searchParam ?? ''
  const [page, setPage] = useQueryPage()
  const { editingId, openNew, openEdit, close } = useRoutedEditor(WAREHOUSES_PATH)
  const [deleteError, setDeleteError] = useState('')

  function handleSearchChange(value: string) {
    setSearch(value)
  }

  const filtered = warehouses.filter(w => w.name.toLowerCase().includes(search.toLowerCase()))
  const paged = filtered.slice((page - 1) * PAGE_SIZE, page * PAGE_SIZE)

  async function handleDelete(w: Warehouse) {
    if (!(await confirm({ title: t('confirmDelete.title', { name: w.name }), message: t('confirmDelete.message'), confirmLabel: t('confirmDelete.confirm'), destructive: true }))) return
    setDeleteError('')
    try {
      await remove(w.id)
    } catch (err) {
      setDeleteError(apiErrorText(err) ?? t('unknownError'))
    }
  }

  if (editingId !== null) {
    const existing = editingId === NEW_RECORD ? null : warehouses.find(w => w.id === editingId) ?? null
    if (editingId !== NEW_RECORD && !existing) {
      return loading ? <RecordLoading /> : <RecordNotFound label={t('subject')} onBack={close} />
    }
    return (
      <WarehouseEditPage
        key={editingId}
        warehouse={existing}
        onCreate={create}
        onUpdate={update}
        onClose={close}
      />
    )
  }

  return (
    <div className="flex flex-col h-full">
      {/* Toolbar */}
      <div className={LIST_TOOLBAR}>
        <div className={clsx('flex items-center gap-3 px-5 py-3 border-b border-line bg-sunken shrink-0', LIST_TOOLBAR_ROW)}>
          <div className="relative flex-1 max-w-sm">
            <Search size={13} className="absolute left-3 top-1/2 -translate-y-1/2 text-ink-4" />
            <input
              value={search}
              onChange={e => handleSearchChange(e.target.value)}
              placeholder={t('searchPlaceholder')}
              className="w-full pl-8 pr-3 py-1.5 text-xs rounded-lg bg-raised border-line border text-ink placeholder-ink-4 outline-none focus:ring-1 focus:ring-focus"
            />
          </div>
          <div className={clsx('flex items-center gap-2 ml-auto', LIST_TOOLBAR_ACTION)}>
            {canAdd && (
              <button
                onClick={openNew}
                className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-accent-solid text-white text-xs hover:bg-accent-solid-hover transition-colors font-medium"
              >
                <Plus size={13} /> {t('new')}
              </button>
            )}
          </div>
        </div>

        {/* Stats strip */}
        <div className={clsx('flex items-center gap-6 px-5 py-2.5 border-b border-line bg-surface shrink-0', LIST_TOOLBAR_ROW)}>
          <span className={clsx('text-xs text-ink-4', LIST_TOOLBAR_LEAD)}>{t('count', { count: filtered.length })}</span>
          {(error || deleteError) && <span className={clsx('text-xs text-danger ml-auto', LIST_TOOLBAR_INLINE)}>{error || deleteError}</span>}
        </div>
      </div>

      {/* Table */}
      <div className="flex-1 overflow-auto">
        <table className="w-full text-xs">
          <thead className="sticky top-0 z-10 bg-sunken border-b border-line">
            <tr>
              <th className="px-2 py-2.5 w-8" />
              <th className="px-3 py-2.5 text-left font-medium text-ink-4 caps-label">{t('colWarehouse')}</th>
              <th className="px-3 py-2.5 w-8" />
            </tr>
          </thead>
          <tbody className="divide-y divide-line/60">
            {loading && (
              <tr><td colSpan={3} className="px-4 py-6 text-center text-ink-4">{t('common:status.loading')}</td></tr>
            )}
            {!loading && filtered.length === 0 && (
              <tr><td colSpan={3} className="px-4 py-6 text-center text-ink-4">{t('empty')}</td></tr>
            )}
            {paged.map(w => (
              <tr
                key={w.id}
                onClick={() => openEdit(w.id)}
                className="group hover:bg-hover/60 transition-colors cursor-pointer"
              >
                <td className="px-2 py-2.5">
                  <div className="w-6 h-6 rounded bg-fill flex items-center justify-center">
                    <WarehouseIcon size={12} className="text-ink-4" />
                  </div>
                </td>
                <td className="px-3 py-2.5 max-w-[280px]">
                  <p className="font-medium text-ink truncate">
                    {w.name}
                    {!w.active && <span className="ml-2 px-1.5 py-0.5 rounded-sm text-2xs font-semibold dark:bg-gray-500/15 bg-gray-100 text-ink-3 align-middle">{t('inactive')}</span>}
                  </p>
                  {(w.city || w.country) && (
                    <p className="text-2xs text-ink-4 truncate">{[w.city, w.country].filter(Boolean).join(', ')}</p>
                  )}
                </td>
                <td className="px-3 py-2.5">
                  <div className="flex items-center gap-1 opacity-0 group-hover:opacity-100 focus-within:opacity-100 transition-opacity">
                    <button aria-label={t('common:actions.edit')}
                      onClick={e => { e.stopPropagation(); openEdit(w.id) }}
                      className="w-6 h-6 flex items-center justify-center rounded hover:bg-hover transition-colors"
                      title={t('common:actions.edit')}
                    >
                      <Edit3 size={12} className="text-ink-3" />
                    </button>
                    {canDelete && (
                      <button aria-label={t('common:actions.delete')}
                        onClick={e => { e.stopPropagation(); handleDelete(w) }}
                        className="w-6 h-6 flex items-center justify-center rounded hover:bg-hover transition-colors"
                        title={t('common:actions.delete')}
                      >
                        <Trash2 size={12} className="text-ink-3 hover:text-danger" />
                      </button>
                    )}
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <Pagination page={page} pageSize={PAGE_SIZE} totalItems={filtered.length} onPageChange={setPage} />
      {confirmDialog}
    </div>
  )
}

// ── Warehouse Edit Page ──────────────────────────────────────────────────────

interface WarehouseEditPageProps {
  warehouse: Warehouse | null
  onCreate: (input: WarehouseInput) => Promise<Warehouse>
  onUpdate: (id: string, input: WarehouseInput) => Promise<Warehouse>
  onClose: () => void
}

function WarehouseEditPage({ warehouse, onCreate, onUpdate, onClose }: WarehouseEditPageProps) {
  const [name, setName] = useState(warehouse?.name ?? '')
  const [address1, setAddress1] = useState(warehouse?.address1 ?? '')
  const [address2, setAddress2] = useState(warehouse?.address2 ?? '')
  const [city, setCity] = useState(warehouse?.city ?? '')
  const [province, setProvince] = useState(warehouse?.province ?? '')
  const [zip, setZip] = useState(warehouse?.zip ?? '')
  const [country, setCountry] = useState(warehouse?.country ?? '')
  const [phone, setPhone] = useState(warehouse?.phone ?? '')
  const [active, setActive] = useState(warehouse?.active ?? true)
  const [saving, setSaving] = useState(false)
  const { t } = useTranslation(['warehouses', 'common'])
  const [formError, setFormError] = useState('')

  async function handleSave(e: React.FormEvent) {
    e.preventDefault()
    setFormError('')
    setSaving(true)
    try {
      const input: WarehouseInput = { name, address1, address2, city, province, zip, country, phone, active }
      if (warehouse) {
        await onUpdate(warehouse.id, input)
      } else {
        await onCreate(input)
      }
      onClose()
    } catch (err) {
      setFormError(apiErrorText(err) ?? t('saveFailed'))
    } finally {
      setSaving(false)
    }
  }

  const labelClass = 'block text-2xs font-medium text-ink-4 caps-label mb-1.5'
  const inputClass = 'w-full px-3 py-2 text-xs rounded-lg bg-raised border border-line text-ink-2 outline-none focus:ring-1 focus:ring-focus transition-shadow'

  return (
    <div className="flex flex-col h-full">
      <div className="flex items-center justify-between px-6 py-4 border-b border-line bg-sunken shrink-0">
        <div>
          <button
            onClick={onClose}
            className="flex items-center gap-1 text-2xs font-medium text-ink-4 hover:text-ink-2 transition-colors mb-1"
          >
            <ArrowLeft size={11} /> {t('back')}
          </button>
          <h1 className="text-xl font-semibold text-ink leading-tight">
            {warehouse ? name || t('edit') : t('new')}
          </h1>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button" onClick={onClose}
            className="px-4 py-2 rounded-lg border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover transition-colors"
          >
            {t('discard')}
          </button>
          <button
            type="submit" form="warehouse-form" disabled={saving || !name.trim()}
            className="px-4 py-2 rounded-lg bg-accent-solid text-white text-xs font-semibold hover:bg-accent-solid-hover disabled:opacity-50 transition-colors"
          >
            {saving ? t('common:actions.saving') : warehouse ? t('common:actions.save') : t('create')}
          </button>
        </div>
      </div>

      <div className="flex-1 overflow-y-auto">
        <div className="max-w-2xl mx-auto p-6 space-y-5">
          <form id="warehouse-form" onSubmit={handleSave} className="space-y-5">
            <div className="rounded-xl border border-line p-4 space-y-3">
              <div className="flex items-center justify-between">
                <h3 className="text-xs font-semibold text-ink">{t('general')}</h3>
                <label className="relative flex items-center gap-2 cursor-pointer shrink-0">
                  <span className="text-2xs font-medium text-ink-3">{t('active')}</span>
                  <span className="relative inline-flex items-center">
                    <input
                      type="checkbox"
                      role="switch"
                      aria-label={t('active')}
                      checked={active}
                      onChange={e => setActive(e.target.checked)}
                      className="sr-only peer"
                    />
                    <span className="w-8 h-4 bg-line rounded-full peer peer-checked:bg-accent-solid transition-colors" />
                    <span className="absolute left-0.5 top-0.5 w-3 h-3 bg-white rounded-full transition-all peer-checked:translate-x-4" />
                  </span>
                </label>
              </div>
              <div>
                <label htmlFor="warehouse-name" className={labelClass}>{t('name')}</label>
                <input
                  id="warehouse-name"
                  type="text" required autoFocus value={name} onChange={e => setName(e.target.value)}
                  className={inputClass}
                />
              </div>
              {formError && (
                <p className="text-xs text-danger bg-red-50 dark:bg-red-500/10 rounded-lg px-2 py-1.5">{formError}</p>
              )}
            </div>

            <div className="rounded-xl border border-line p-4 space-y-3">
              <div>
                <h3 className="text-xs font-semibold text-ink">{t('address')}</h3>
                <p className="text-2xs text-ink-4 mt-0.5">{t('addressHint')}</p>
              </div>
              <div>
                <label htmlFor="warehouse-address1" className={labelClass}>{t('address1')}</label>
                <input
                  id="warehouse-address1"
                  type="text" value={address1} onChange={e => setAddress1(e.target.value)}
                  className={inputClass}
                />
              </div>
              <div>
                <label htmlFor="warehouse-address2" className={labelClass}>{t('address2')}</label>
                <input
                  id="warehouse-address2"
                  type="text" value={address2} onChange={e => setAddress2(e.target.value)}
                  className={inputClass}
                />
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label htmlFor="warehouse-city" className={labelClass}>{t('city')}</label>
                  <input
                    id="warehouse-city"
                    type="text" value={city} onChange={e => setCity(e.target.value)}
                    className={inputClass}
                  />
                </div>
                <div>
                  <label htmlFor="warehouse-province" className={labelClass}>{t('province')}</label>
                  <input
                    id="warehouse-province"
                    type="text" value={province} onChange={e => setProvince(e.target.value)}
                    className={inputClass}
                  />
                </div>
                <div>
                  <label htmlFor="warehouse-zip" className={labelClass}>{t('zip')}</label>
                  <input
                    id="warehouse-zip"
                    type="text" value={zip} onChange={e => setZip(e.target.value)}
                    className={inputClass}
                  />
                </div>
                <div>
                  <label htmlFor="warehouse-country" className={labelClass}>{t('country')}</label>
                  <input
                    id="warehouse-country"
                    type="text" value={country} onChange={e => setCountry(e.target.value)}
                    className={inputClass}
                  />
                </div>
              </div>
              <div>
                <label htmlFor="warehouse-phone" className={labelClass}>{t('phone')}</label>
                <input
                  id="warehouse-phone"
                  type="tel" value={phone} onChange={e => setPhone(e.target.value)}
                  className={inputClass}
                />
              </div>
            </div>
          </form>
        </div>
      </div>
    </div>
  )
}
