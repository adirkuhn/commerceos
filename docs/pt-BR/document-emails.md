<!-- source: a0b3bc988557 -->
# E-mails de documentos e de conta

Faturas, notas de crédito, lembretes de pagamento, orçamentos e confirmações de pedido vão por e-mail com os seus próprios modelos da Central de mensagens, na [aparência dos e-mails](email-look.md) da loja, com o PDF em anexo (e o arquivo UBL de uma fatura quando você pede). Central de mensagens ▸ *Modelos*:

| Modelo | Categoria | Vai com |
|---|---|---|
| Fatura a pagar | Faturas | uma fatura com algo ainda a pagar |
| Fatura já paga | Faturas | uma fatura sem nada a pagar (paga no checkout, ou antes de ser enviada) |
| Nota de crédito | Faturas | uma nota de crédito; ela cita a fatura que credita |
| Lembrete de pagamento | Faturas | um lembrete de uma fatura atrasada, à mão ou no calendário do fluxo |
| Orçamento | Orçamentos | um orçamento para ler |
| Orçamento para responder online | Orçamentos | um orçamento que o cliente aceita com assinatura ou recusa online; o link é um botão na cor da loja |
| Orçamento assinado online | Orçamentos | o orçamento assinado, a quem o aceitou e à loja |
| Confirmação do pedido (PDF) | Compra | a confirmação de um pedido de venda |

O mesmo vale para os e-mails sobre a conta de um cliente, enviados pelo site da loja ou pelas páginas de clientes, cada um com o seu link como botão na cor da loja:

| Modelo | Categoria | Vai com |
|---|---|---|
| Link de acesso | Conta do cliente | um cliente pedindo para entrar no site da loja; o link vale uma vez |
| Confirmação da newsletter | Conta do cliente | uma inscrição na newsletter; a pessoa fica inscrita depois de confirmar, e pode cancelar por ele |
| Novo e-mail: confirmar | Conta do cliente | um cliente trocando de e-mail, para o endereço novo; a loja aprova a troca depois |
| E-mail alterado | Conta do cliente | para o endereço antigo, quando a loja aprova a troca |
| Link de confirmação do WhatsApp | Conta do cliente | um cliente pedindo as atualizações do envio pelo WhatsApp; o link confirma o número |

E o e-mail a um fornecedor sobre os itens faltando, danificados e perdidos de um pedido de compra, no idioma da loja:

| Modelo | Categoria | Vai com |
|---|---|---|
| Problemas com o fornecedor | Fornecedores | os problemas de um pedido de compra, enviados por e-mail (ou copiados) da sua página; os itens agrupados por tipo, cada um nas palavras do próprio fornecedor |

A página do pedido de compra começa o e-mail e o texto copiado por ele, para os problemas que você escolheu. Enviado sem mudanças, vai como o modelo, na aparência da loja; alterado, vai como você escreveu, na moldura da loja.

Cada notificação que as suas configurações de notificação enviam por e-mail à equipe também vai num modelo, com as palavras da própria notificação:

| Modelo | Categoria | Vai com |
|---|---|---|
| Notificação da equipe | Equipe | cada notificação enviada por e-mail à equipe (Configurações ▸ *Notificações*): o título, a mensagem e um link para abri-la |

Quanto tempo um link vale (`{{minutes}}`, `{{days}}`, `{{hours}}`) vem do próprio link, então o texto sempre diz a verdade. O histórico de mensagens enviadas guarda esses e-mails sem os links que funcionam.

Toda loja recebe todos, em inglês, holandês e português. Nenhuma regra de automação os envia: os próprios documentos os enviam, à mão, por uma regra de pedido, agendados, de uma fatura recorrente, como lembrete, num envio em lote ou quando um orçamento é assinado; o site da loja e as páginas de clientes enviam os e-mails de conta, a página de um pedido de compra os problemas com o fornecedor, as notificações a notificação da equipe. Por isso não têm o botão *Ativado*, uma regra não pode usá-los e nenhum modelo novo começa de um deles.

## O que dizem

Cumprimentam o cliente pelo primeiro nome. A fatura de um pedido cita o pedido que o cliente conhece, `#{{order_number}}`, e não o número da fatura (que está no PDF). Uma nota de crédito cita o pedido da fatura que credita. Uma fatura sem pedido cita a fatura. O orçamento assinado não cumprimenta ninguém pelo nome, pois vai também para a loja.

As variáveis:

- Faturas: `customer_name`, `customer_first_name`, `order_number`, `invoice_number`, `invoice_date`, `due_date`, `amount`, `unpaid`, `payment_reference`, `iban`, `account_holder`. Uma nota de crédito acrescenta `credit_note_number` e `credited_invoice_number`; um lembrete acrescenta `reminder_count` e `days_overdue`.
- Orçamentos: `customer_name`, `customer_first_name`, `quote_number`, `quote_date`, `valid_until` (vazio num orçamento sem data final), `amount`; o orçamento online acrescenta `link`.
- Confirmação do pedido: `customer_name`, `customer_first_name`, `order_number`, `order_date`, `amount`.
- Link de acesso: `customer_first_name` (quando a loja conhece o cliente), `link`, `minutes`.
- Confirmação da newsletter: `confirm_link`, `unsubscribe_link`, `days`; `store_name` é o nome do site da loja.
- Novo e-mail: `customer_first_name`, `new_email`, `link`, `hours`. E-mail alterado: `customer_first_name`, `new_email`.
- Link de confirmação do WhatsApp: `customer_first_name`, `link`, `hours`.
- Problemas com o fornecedor: `supplier_name`, `po_ref` (`#` e o começo do id do pedido), `order_date`; por tipo `has_missing`/`missing_items`, `has_damaged`/`damaged_items`, `has_lost`/`lost_items`, cada item com `quantity`, `item`, `supplier_code`, `reason`, e um faltando com `ordered` e `received`.
- Notificação da equipe: `title`, `message`, `link` (vazio quando a notificação não abre nada). O assunto é `CommerceOS: {{title}}`; o título e a mensagem vêm no idioma da empresa.
- Todos: da loja `store_name`, `store_email` e `store_phone`.

## Assuntos

Central de mensagens ▸ *Modelos* lista cada modelo sob o seu assunto: Pedidos (confirmações, mudanças de status, reembolsos, itens alterados), Envio, Faturas, Orçamentos, Conta do cliente, Fornecedores, Estoque, Equipe e Outros (os seus). Os botões acima da lista mostram um assunto; o endereço o guarda (`?topic=account`), então recarregar ou compartilhar o link abre a mesma lista.

## O texto próprio de um fluxo

Um fluxo (Configurações ▸ *Fluxos*) ainda pode ter o seu próprio texto de e-mail de fatura, de lembrete ou de orçamento online, por idioma. Onde tem, esse texto vai no lugar do modelo, na moldura da loja (o de um orçamento online com o botão embaixo), e o modelo na Central de mensagens lista o fluxo e os seus idiomas, com um link para ele. Enquanto o texto de um fluxo for o padrão, vai o modelo. Nos textos de fatura próprios de um fluxo também dá para usar `{customer_first_name}` e `{order_number}`.

## O formulário de envio

O formulário de envio começa com o assunto e a mensagem do modelo e diz de qual modelo vêm, com um link para ele. Os valores de uma fatura ficam entre chaves (`{order_number}`), preenchidos quando sai; o `{link}` de um orçamento online é criado quando sai. Enviado sem mudanças, o e-mail vai como o modelo, na aparência da loja. Alterado à mão, vai como você escreveu, na moldura da loja. Um e-mail de fatura agendado é preenchido quando sai: um que foi pago no meio-tempo vai com *Fatura já paga*, e um cuja fatura passou para outro fluxo vai com o e-mail desse fluxo.
