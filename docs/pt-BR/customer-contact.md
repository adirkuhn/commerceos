<!-- source: 549d00ab1684 -->
# Preferências de contato do cliente

O cliente escolhe como quer ser avisado sobre os envios: por e-mail, por WhatsApp ou pelos dois. Esta página explica a escolha, quando o WhatsApp é usado e onde as alterações ficam registradas.

## O que a escolha cobre

| Mensagem | Segue a escolha |
|---|---|
| [Mensagens do pacote](parcel-messages.md) (gatilhos *Pacote chegou a uma etapa* e *Atualização do status do envio* da Central de mensagens) | Sim |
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

O cartão do WhatsApp em **Integrações** pergunta ao gateway se o celular da loja está vinculado, cada vez que a página abre:

- **WhatsApp vinculado**: as mensagens saem.
- **Aguardando a leitura do QR code**: abra o QR code do gateway e leia com o celular da loja.
- **WhatsApp não vinculado**: o celular foi desvinculado (por exemplo, saiu da conta no celular); o motivo do gateway aparece quando a chave de administrador abaixo está definida. Vincule de novo no gateway.
- **O gateway recusou a chave da instância**: corrija a chave em **Credenciais**.
- **O gateway não responde**: o gateway está fora do ar ou inacessível. Nada é alterado; verifique mais tarde.

O número pode ser preenchido para você. O gateway só informa qual número está vinculado para a sua chave de administrador, então adicione a **Chave de administrador do gateway** na janela do número do WhatsApp (`integrations.connections.whatsapp_gateway_key`). Ela é guardada criptografada e nunca é mostrada de novo. Então:

- Um número vazio é preenchido com o vinculado quando alguém que pode definir o número abre a página.
- Um número já salvo nunca é trocado sozinho. Quando ele é diferente do vinculado, o cartão mostra os dois e oferece **Usar o número vinculado**.

Sem a chave de administrador, o estado continua aparecendo e o número é digitado à mão.

### O assistente do WhatsApp

O assistente responde sozinho às mensagens de WhatsApp dos clientes: estoque, preço e validade de um produto (`STOCK`, `PRICE`, `EXPIRY`, `INFO`), pedidos pelo chat (`ORDER`, `CART`, `CHECKOUT`) e a leitura por IA quando ela está ligada. Ele fica **desligado** até você ligá-lo em **Integrações ▸ WhatsApp ▸ Assistente do WhatsApp** (`integrations.connections.whatsapp_assistant`), também nas conexões feitas antes de existir essa opção. O número da loja costuma ser aquele em que os clientes escrevem para uma pessoa.

Enquanto ele está desligado:

- As mensagens dos clientes não recebem resposta. Elas ficam salvas na conversa de WhatsApp do cliente para você ler.
- A confirmação do número por link e o `STOP` continuam funcionando e respondendo.
- As mensagens de envio e as outras regras de mensagens não são afetadas.

As respostas do assistente são em inglês.

## Parar o WhatsApp

O cliente que responde **STOP** (ou PARAR, STOPPEN) do número confirmado não recebe mais mensagens por WhatsApp; a equipe pode fazer o mesmo com **Parar WhatsApp** (`contacts.customer_whatsapp.stop`). As atualizações de envio passam a ir por e-mail. O número é mantido, então as mensagens que o cliente ainda escrever continuam sendo dele, mas nada é enviado para ele até ser confirmado de novo.

## Definir a escolha

Abra o cliente e use **Preferências de contato ▸ Atualizações de envio**. Donos e administradores podem alterar; outro usuário precisa da regra `contacts.customer_contact_preference.update`.

## Em que idioma vão as mensagens

Uma mensagem sobre um pedido vai no idioma desse pedido: o que o cliente usou na loja, ou escolheu depois para o pedido na página dele. O idioma do pedido é lido de novo a cada importação, então uma mudança na loja também chega ao CommerceOS. Quando o pedido não tem idioma, vale o idioma do cliente, depois o da loja (**Configurações ▸ Localização**). A equipe ainda pode escolher o idioma de uma mensagem na tela de revisão da embalagem.

As respostas sobre o número de WhatsApp do cliente (a confirmação, um link que não vale mais, um número em uso, STOP, o código) e os e-mails com o link do WhatsApp ou sobre um novo e-mail usam o primeiro idioma conhecido:

1. o idioma do pedido com que o link foi pedido (`order_number`);
2. o idioma do pedido mais recente do cliente que tenha um;
3. o idioma do cliente;
4. o idioma da loja.

Só vão em inglês quando nenhum deles é conhecido. Uma mensagem com um token que não corresponde a nenhum link é respondida no idioma da loja, ou no do cliente quando o número de onde ela vem é de um cliente conhecido.

O idioma do próprio cliente (no cadastro, usado em faturas e orçamentos) segue o idioma dos pedidos dele até a equipe defini-lo à mão: no cliente, com a ação de idioma na lista de clientes, ou guardando o idioma de uma mensagem. Um idioma que o cliente já tinha antes desta mudança conta como definido à mão.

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

## Pelo site da própria loja

Uma loja virtual pode deixar o cliente conectado fazer essas escolhas na página da conta, no site da loja. Quem chama a API de contato é o **servidor** da loja, nunca o navegador do cliente:

1. Em **Configurações ▸ Chaves de API**, crie uma chave do tipo **Servidor**. Guarde-a em segredo, no servidor da loja. Uma chave de loja, que pode ficar num navegador, é recusada (`403 API_KEY_SERVER_ONLY`).
2. O servidor chama, com `Authorization: Bearer <chave de servidor>`, indicando o cliente pelo e-mail com que ele entra, no corpo:

| Chamada | Faz |
|---|---|
| `POST /api/v1/channel/v1/contacts/lookup` `{email}` | como ele recebe avisos do envio e se o WhatsApp está confirmado |
| `POST /api/v1/channel/v1/contacts/tracking` `{email, tracking_channel}` | email, whatsapp ou both |
| `POST /api/v1/channel/v1/contacts/email-changes` `{email, new_email}` | pede um novo endereço: link de confirmação e depois aprovação da equipe, como acima |
| `POST /api/v1/channel/v1/contacts/whatsapp-links` `{email}` | envia ao cliente, por e-mail, um link para confirmar o WhatsApp (ou o devolve, abaixo) |
| `POST /api/v1/channel/v1/contacts/whatsapp-stop` `{email}` | para o WhatsApp |

O site da loja só deve enviar o e-mail do cliente conectado ali. **Nenhuma resposta diz se o CommerceOS conhece um e-mail** (exceto o link devolvido, abaixo): um desconhecido aparece como um cliente que nunca escolheu (e-mail, não confirmado), e uma alteração para ele é aceita (`202`) e não faz nada. O link do WhatsApp vai por e-mail para o próprio endereço do cliente, nunca na resposta. As alterações aparecem no histórico de contato do cliente como feitas por *customer:shop*. Uma loja faz no máximo 120 chamadas por minuto (`429 RATE_LIMITED`). O contrato completo é `backend/api/channelcontacts/openapi.yaml`.

### Um toque até o WhatsApp a partir do e-mail da própria loja

O e-mail de pedido da própria loja pode ter um botão que leva o cliente direto ao WhatsApp, sem um segundo e-mail do CommerceOS. Quando o botão é tocado, o servidor da loja pede o link e redireciona o cliente para ele:

`POST /api/v1/channel/v1/contacts/whatsapp-links` `{email, delivery: "return", order_number?, external_order_id?, tracking_channel?}`

- A resposta é `200 {"data": {"url": "https://wa.me/…", "expires_at": "…"}}`, com `Cache-Control: no-store`. Nada é enviado por e-mail. Abrir o link e enviar a mensagem confirma o número de onde ela sai, como acima; o link funciona uma vez, por 24 horas.
- `order_number`, o número do pedido na loja, escolhe o cliente desse pedido quando vários clientes têm o mesmo e-mail.
- **Um pedido que ainda não está no CommerceOS é buscado na loja.** O botão costuma ser tocado logo depois do pagamento, antes de a importação agendada passar. O CommerceOS então lê esse único pedido na loja e o importa, com a mesma importação que o agendamento faz (mesmo cliente, estoque e regras; nunca um segundo pedido), e o link vem na mesma resposta. Só um pedido com exatamente esse número é aceito. Se a loja numera os pedidos com um plugin, envie também `external_order_id`, o id do pedido no WooCommerce, para encontrá-lo com exatidão. Para isso a loja precisa de uma importação de pedidos ativa (**Configurações ▸ Canais e integrações ▸ Integrações**, o agendamento de pedidos da loja).
- A busca espera no máximo uns 4 segundos. Quando a loja está lenta ou fora do ar, o número já foi pedido no último minuto, ou a loja pediu mais de 20 pedidos nesse minuto, `url` é `null` e o pedido chega com a próxima importação agendada. Uma importação que demorou mais termina sozinha.
- `tracking_channel` (`whatsapp` ou `both`) muda como o cliente recebe avisos do envio, mas só depois que o número é confirmado. A alteração aparece no histórico de contato como feita por *customer:whatsapp*.
- Quando nenhum cliente corresponde, `url` e `expires_at` são `null`. Isso diz ao servidor da loja se um e-mail é de um cliente; só uma chave de servidor pode perguntar. Uma chave de loja é recusada (`403 API_KEY_SERVER_ONLY`).
- Sem conexão de WhatsApp, ou sem número de WhatsApp da loja, a resposta é `422` (`CUSTOMER_WHATSAPP_NOT_CONNECTED`, `CUSTOMER_WHATSAPP_SHOP_NUMBER_MISSING`). São feitos no máximo 5 links por hora para um cliente (`429 CUSTOMER_PHONE_LINK_RATE_LIMITED`).

Com segurança:

- **Comprove que a pessoa controla o e-mail.** Quem envia a mensagem coloca o próprio número nesse cliente. Ponha no botão um token assinado pela loja, válido só para esse e-mail (e pedido), ou peça ao cliente que entre na conta antes. Nunca tire o e-mail de um campo de formulário.
- **O link é um segredo de uso único.** Não o registre em log, não o guarde nem o coloque no próprio e-mail: peça-o quando o botão for tocado e redirecione na hora.
- **Quando a resposta é `url: null`, mostre uma página de "tentar de novo".** Uma loja que demorou demais para responder, ou um e-mail que não é o do cliente do pedido, não dá link. A resposta nunca diz qual dos dois.
