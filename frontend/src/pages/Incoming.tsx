import { useLocation, useNavigate } from 'react-router-dom'
import { useAuth } from '../auth/AuthContext'
import { useCanWrite } from '../auth/useCanWrite'
import { actionRules } from '../auth/actionRules'
import { idFromPath } from '../routes'
import { IncomingDocumentPage } from '../incoming/IncomingDocumentPage'
import { IncomingList } from '../incoming/IncomingList'

// Incoming documents: the list at /incoming, a document at /incoming/<id>.
export default function Incoming() {
  const { token, user } = useAuth()
  // The role guard's rules for uploading a document, and for starting an
  // empty one, which saves itself as it is typed.
  const canCreate = useCanWrite(actionRules('incoming.upload'))
  const canNew = useCanWrite(actionRules('incoming.new'))
  const canIgnoreSender = useCanWrite(actionRules('incoming.ignoreSender'))
  const location = useLocation()
  const navigate = useNavigate()
  const id = idFromPath(location.pathname, '/incoming')
  const open = (docId: string) => navigate(`/incoming/${encodeURIComponent(docId)}`)
  if (id) {
    return <IncomingDocumentPage key={id} token={token ?? ''} id={id} onBack={() => navigate('/incoming')} onOpen={open}
      canMakeAssets={!!user && user.role !== 'customer_user'} canIgnoreSender={canIgnoreSender} />
  }
  return <IncomingList token={token ?? ''} onOpen={open} canCreate={canCreate} canNew={canNew} />
}
