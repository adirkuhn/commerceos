<!-- source: bfc8ab103ce0 -->
# Preferências de contato do cliente

O cliente escolhe como quer ser avisado sobre os envios: por e-mail, por WhatsApp ou pelos dois. Esta página explica a escolha, quando o WhatsApp é usado e onde as alterações ficam registradas.

## O que a escolha cobre

| Mensagem | Segue a escolha |
|---|---|
| Status do envio (gatilho *Status do envio* da Central de mensagens, e o texto de entrega no WhatsApp) | Sim |
| Pedido feito, status do pedido, fatura, reembolso e mudanças na embalagem | Não. Vão como o modelo e a regra dizem, sempre com e-mail |

O cliente que nunca escolheu recebe as atualizações de envio por e-mail.

## Quando o WhatsApp é usado

O WhatsApp só é usado quando tudo isto vale:

1. O cliente escolheu **WhatsApp** ou **E-mail e WhatsApp**.
2. Ele tem um número de WhatsApp **confirmado**: mostrou que o número é dele.
3. A conexão de WhatsApp da loja está configurada.
4. O modelo da regra tem um texto para WhatsApp.

Se o WhatsApp não puder ser usado, o cliente recebe um e-mail no lugar, para ninguém ficar sem a mensagem. Quando o cliente escolheu só WhatsApp e a mensagem foi por lá, o e-mail aparece como ignorado em **Central de mensagens ▸ Enviadas**, com esse motivo.

Um número não confirmado nunca é usado, em nenhuma mensagem.

### Quais números estão confirmados

- O cliente que escreveu para a loja pelo WhatsApp tem esse número confirmado. Ele recebe as atualizações de envio por e-mail e WhatsApp até escolher outra coisa. Isso vale também para clientes que já tinham número antes deste recurso: nada muda para eles.
- Um número de um pedido da loja virtual ou do endereço de cobrança não é um número de WhatsApp e não é usado.
- Um número que a equipe confirma com o cliente, por link ou por código (abaixo).

## Confirmar um número de WhatsApp

Abra o cliente: **Preferências de contato** oferece dois jeitos. Donos e administradores podem usar os dois; outro usuário precisa de `contacts.customer_whatsapp_verifications.create` (e `.confirm` para o código).

**Por link do WhatsApp** (o jeito fácil). O CommerceOS cria um link; envie ao cliente por e-mail ou chat, ou abra no celular dele. Ele abre o WhatsApp com uma mensagem curta para a loja, como `CONFIRM-K7QM2XPA`. Quando o cliente envia, o número de onde ela vem passa a ser o número confirmado dele, e ele recebe uma resposta de agradecimento. Ninguém digita nada. Um link vale uma vez, por 24 horas.

**Por código** (ao telefone com o cliente). Informe o número com o código do país (`+31 6 12345678`) e escolha **Enviar código**. O cliente recebe um código de seis dígitos no WhatsApp e lê para você. O código vale 10 minutos e aceita 5 tentativas. No máximo 3 códigos por hora vão para um número, e 5 para um cliente.

Nos dois casos, um número que já pertence a outro cliente é recusado: se forem a mesma pessoa, junte os dois clientes. Cada confirmação fica no histórico de contato.

### Configuração: o número de WhatsApp da loja

Os links precisam do número de WhatsApp da própria loja, para o qual os clientes escrevem. Defina em **Integrações ▸ WhatsApp ▸ Número do WhatsApp** (`integrations.connections.whatsapp_number`). Os códigos precisam só de uma conexão de WhatsApp funcionando.

## Parar o WhatsApp

O cliente que responde **STOP** (ou PARAR, STOPPEN) do número confirmado não recebe mais mensagens por WhatsApp; a equipe pode fazer o mesmo com **Parar WhatsApp** (`contacts.customer_whatsapp.stop`). As atualizações de envio passam a ir por e-mail. O número é mantido, então as mensagens que o cliente ainda escrever continuam sendo dele, mas nada é enviado para ele até ser confirmado de novo.

## Definir a escolha

Abra o cliente e use **Preferências de contato ▸ Atualizações de envio**. Donos e administradores podem alterar; outro usuário precisa da regra `contacts.customer_contact_preference.update`.

## Histórico de contato

**Preferências de contato ▸ Histórico de contato** lista cada alteração nas preferências de contato do cliente: o que mudou, o valor antes e depois, e quando. Os valores ficam no CommerceOS; o evento `customers.customer.contact_preference_changed` leva só a escolha.

## Trocar o e-mail

O e-mail do cliente é trocado por um pedido, para que ninguém leve as mensagens de outra pessoa para a própria caixa:

1. Abra o cliente e escolha **Trocas de e-mail ▸ Trocar e-mail** (`contacts.customer_email_changes.create`). Informe o novo endereço.
2. O novo endereço recebe um e-mail com um link (vale 48 horas). O cliente abre e escolhe **Confirmar**. Só abrir o link não faz nada, então um verificador de e-mail que abre links não confirma nada.
3. A equipe recebe a notificação *… quer um novo e-mail*. Ela abre a página do próprio pedido, com o endereço antigo e o novo. Escolha **Aprovar** ou **Recusar**, com um motivo se quiser (`contacts.customer_email_changes.approve` / `.refuse`).
4. Aprovado, o novo endereço passa a ser o e-mail do cliente, a troca fica no histórico de contato e o endereço antigo recebe um e-mail avisando.

Até o pedido ser aprovado, o endereço antigo continua em uso. Um novo pedido substitui um que está aberto. Um link recusado, substituído ou vencido não confirma mais nada.

**Pedidos em aberto mantêm o endereço com que foram feitos**, inclusive as etiquetas de envio: o pedido é o registro daquela venda. Pedidos novos e mensagens ao cliente usam o novo endereço.

**O e-mail não pode ser removido.** As transportadoras precisam dele para avisar o cliente sobre o pacote, então salvar um cliente sem o e-mail que ele tinha é recusado. A equipe continua podendo editar o e-mail no formulário do cliente, porque conhece o cliente; o pedido é para trocas que o cliente pede.

## Próximos passos

A issue [#344](https://github.com/adirkuhn/commerceos/issues/344) acrescenta, em etapas seguintes:

- uma API para o servidor de uma loja virtual ler e alterar isso
