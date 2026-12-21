import { useEffect, useState } from 'react'
import { Download } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { fetchIncomingFile } from './api'
import type { IncomingAttachment } from './types'

const SHOWN = new Set(['application/pdf', 'image/png', 'image/jpeg'])

// A document's file, shown as it is: a PDF in the browser's viewer, an
// image as an image. Other files (an XML e-invoice) only download.
export function IncomingFilePreview({ token, documentId, file }: { token: string; documentId: string; file: IncomingAttachment }) {
  const { t } = useTranslation('incoming')
  const [url, setUrl] = useState<string | null>(null)
  // The name it downloads as: supplier and reference once known.
  const [name, setName] = useState<string | null>(null)
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    let live = true
    let made: string | null = null
    setUrl(null)
    setFailed(false)
    fetchIncomingFile(token, documentId, file.id)
      .then(({ blob, name }) => {
        if (!live) return
        made = URL.createObjectURL(blob)
        setUrl(made)
        setName(name)
      })
      .catch(() => { if (live) setFailed(true) })
    return () => {
      live = false
      if (made) URL.revokeObjectURL(made)
    }
  }, [token, documentId, file.id])

  const download = url && (
    <a href={url} download={name ?? file.file_name} className="inline-flex items-center gap-1 text-xs text-accent hover:underline">
      <Download size={12} /> {t('files.download', { name: name ?? file.file_name })}
    </a>
  )

  if (failed) return <p role="alert" className="p-6 text-xs text-danger">{t('files.previewFailed')}</p>
  if (!url) return null
  if (!SHOWN.has(file.content_type)) {
    return <div className="p-6 space-y-2 text-xs text-ink-3"><p>{t('files.noPreview')}</p>{download}</div>
  }
  return (
    <div className="flex flex-col h-full">
      {file.content_type === 'application/pdf'
        ? <iframe src={url} title={file.file_name} className="flex-1 w-full min-h-96 bg-raised" />
        : <div className="flex-1 overflow-auto p-4"><img src={url} alt={file.file_name} className="max-w-full h-auto mx-auto" /></div>}
      <div className="px-4 py-2 border-t border-line">{download}</div>
    </div>
  )
}
