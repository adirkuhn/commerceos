<!-- source: 7f0d59cb4aaf -->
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

## Definir a escolha

Abra o cliente e use **Preferências de contato ▸ Atualizações de envio**. Donos e administradores podem alterar; outro usuário precisa da regra `contacts.customer_contact_preference.update`.

## Histórico de contato

**Preferências de contato ▸ Histórico de contato** lista cada alteração nas preferências de contato do cliente: o que mudou, o valor antes e depois, e quando. Os valores ficam no CommerceOS; o evento `customers.customer.contact_preference_changed` leva só a escolha.

## Próximos passos

A issue [#344](https://github.com/adirkuhn/commerceos/issues/344) acrescenta, em etapas seguintes:

- confirmar um número de WhatsApp com um código de uso único, e parar as mensagens por WhatsApp
- trocar o e-mail como um pedido que o cliente confirma e a equipe aprova
- uma API para o servidor de uma loja virtual ler e alterar isso
