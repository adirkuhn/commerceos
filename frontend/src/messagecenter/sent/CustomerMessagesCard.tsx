import { useState } from 'react'
import { SentMessagesCard } from './SentMessagesCard'
import { CustomerMessagesActions } from './CustomerMessagesActions'

// CustomerMessagesCard is the customer page's Messages card: their sent
// emails and WhatsApp messages, with the personal-data export and erase;
// erasing reads the list again.
export function CustomerMessagesCard({ customerId }: { customerId: string }) {
  const [version, setVersion] = useState(0)
  return (
    <SentMessagesCard filter={{ customer_id: customerId }} version={version}
      actions={<CustomerMessagesActions customerId={customerId} onErased={() => setVersion(v => v + 1)} />} />
  )
}
