<!-- source: 9e371456fe56 -->
# E-mails de fatura

Faturas, notas de crédito e lembretes de pagamento vão por e-mail com os seus próprios modelos da Central de mensagens, na [aparência dos e-mails](email-look.md) da loja, com o PDF em anexo (e o arquivo UBL quando você pede). Central de mensagens ▸ *Modelos*, categoria *Faturas*:

| Modelo | Vai com |
|---|---|
| Fatura a pagar | uma fatura com algo ainda a pagar |
| Fatura já paga | uma fatura sem nada a pagar (paga no checkout, ou antes de ser enviada) |
| Nota de crédito | uma nota de crédito; ela cita a fatura que credita |
| Lembrete de pagamento | um lembrete de uma fatura atrasada, à mão ou no calendário do fluxo |

Toda loja recebe os quatro, em inglês, holandês e português. Nenhuma regra de automação os envia: as próprias faturas os enviam, à mão, por uma regra de pedido, agendados, de uma fatura recorrente ou como lembrete. Por isso não têm o botão *Ativado*, e uma regra não pode usá-los.

## O que dizem

A fatura de um pedido cita o pedido que o cliente conhece, `#{{order_number}}`, e não o número da fatura (que está no PDF), e cumprimenta o cliente pelo primeiro nome. Uma nota de crédito cita o pedido da fatura que credita. Uma fatura sem pedido cita a fatura.

As variáveis: `customer_name`, `customer_first_name`, `order_number`, `invoice_number`, `invoice_date`, `due_date`, `amount`, `unpaid`, `payment_reference`, `iban`, `account_holder`, e da loja `store_name`, `store_email` e `store_phone`. Uma nota de crédito acrescenta `credit_note_number` e `credited_invoice_number`; um lembrete acrescenta `reminder_count` e `days_overdue`.

## O texto próprio de um fluxo

Um fluxo (Configurações ▸ *Fluxos*) ainda pode ter o seu próprio texto de e-mail ou de lembrete, por idioma. Onde tem, esse texto vai no lugar do modelo, na moldura da loja, e o modelo na Central de mensagens lista o fluxo e os seus idiomas, com um link para ele. Enquanto o texto de um fluxo for o padrão, vai o modelo. No texto próprio de um fluxo também dá para usar `{customer_first_name}` e `{order_number}`.

## O formulário de envio

O formulário de envio começa com o assunto e a mensagem do modelo, com os valores entre chaves (`{order_number}`), e diz de qual modelo vêm. Enviado sem mudanças, o e-mail vai como o modelo, na aparência da loja. Alterado à mão, vai como você escreveu, na moldura da loja. Um e-mail agendado é preenchido quando sai: um que foi pago no meio-tempo vai com *Fatura já paga*.
