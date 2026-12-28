<!-- source: f015e9fcb6b5 -->
# Mensagens de reembolso

O cliente recebe um e-mail para cada reembolso do pedido: "Reembolso efetuado" quando o dinheiro é devolvido, ou "Reembolso em análise" enquanto a equipe verifica antes. Os dois são modelos prontos em Central de mensagens ▸ Modelos, com as regras em Automações.

## O que a mensagem diz

"Reembolso efetuado" informa:

- o item reembolsado e o valor devolvido;
- o restante do pedido, ou que o pedido agora está reembolsado por completo;
- a nota de crédito, anexada em PDF, quando a nota de crédito do reembolso está emitida.

Os modelos podem usar `refund_amount`, `item_name`, `quantity`, `refunded_total` (todos os reembolsos do pedido pagos até agora), `remaining_total`, `refund_full` (verdadeiro quando o pedido inteiro foi devolvido) e `credit_note_number`. Um bloco mostra o texto só num reembolso total, ou (com `^`) só num parcial:

```text
{{#refund_full}}Seu pedido agora está reembolsado por completo.{{/refund_full}}
{{^refund_full}}Restante do pedido: {{remaining_total}}{{/refund_full}}
```

"Reembolso efetuado" só é enviado depois que o reembolso é pago: pela rota de pagamento (Stripe, Revolut, WooCommerce), associado pela equipe a um que a rota fez, ou marcado como pago manualmente. Nunca diz que o dinheiro foi devolvido quando não foi.

## Um reembolso, uma mensagem

- Um reembolso é avisado uma vez. O mesmo reembolso avisado de novo (um evento entregue duas vezes, uma nova tentativa) não envia nada; dois reembolsos parciais de um pedido são duas mensagens.
- Um reembolso que a embalagem já avisou ao cliente ("itens alterados" com a mensagem ao cliente ligada) não recebe também "Reembolso efetuado" nem "Reembolso em análise".
- Uma nota de crédito emitida depois que a mensagem saiu não vai numa segunda mensagem. Envie-a pela página da fatura se o cliente precisar.
- Um pedido sem endereço de e-mail não envia nada; Enviadas mostra como ignorado, com o motivo.

Os envios ficam em Central de mensagens ▸ Enviadas e pedem confirmação de leitura, como os outros e-mails ao cliente.

## Pedidos WooCommerce e Bol

O WooCommerce envia os próprios e-mails de reembolso, e o Bol avisa os clientes dele, então esses pedidos ficam de fora por padrão (a condição das regras *channel_tells_refund = false*):

- Pedidos do **Bol** nunca recebem estas mensagens.
- Pedidos do **WooCommerce** recebem quando você liga Central de mensagens ▸ Automações ▸ *Mensagens para pedidos WooCommerce* ▸ *Enviar as mensagens de reembolso também para pedidos WooCommerce*. Começa desligado, então a loja mantém o comportamento de hoje até escolher.

**Reembolsos feitos no admin do WooCommerce não são informados.** O CommerceOS não os importa, então não envia mensagem para eles. Se você ligar estas mensagens e desligar o e-mail de reembolso do próprio WooCommerce, os clientes reembolsados pelo admin do WooCommerce ficam sem mensagem: faça esses reembolsos pelo CommerceOS, ou mantenha o e-mail do WooCommerce ligado.

## O que mudou

Antes, as regras de reembolso ignoravam todo pedido WooCommerce e Bol, a mensagem dava só o valor, e um reembolso marcado como pago manualmente não enviava nada. Uma regra de reembolso sem mudanças passou para a nova condição, e os modelos cujos textos nunca foram editados receberam os textos novos.
