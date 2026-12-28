<!-- source: 77507ad84edc -->
# Faturar pedidos antigos

Uma regra de pedidos fatura os pedidos a partir do dia em que é ligada. Os pedidos pagos de antes disso ficam sem fatura. Em Faturas ▸ **Faturar pedidos antigos**, você fatura todos de uma vez.

## Como funciona

1. Escolha um período. Você também pode escolher um canal (loja virtual, caixa, bol…) e um código de forma de pagamento, como `revolut_cc`.
2. Clique em **Verificar**. Nada é gravado ainda. Você vê cada pedido do período sem fatura e que não foi cancelado nem falhou, do mais antigo ao mais novo, com a sua situação.
3. Clique em **Faturar N pedidos**. Cada pedido pronto recebe a sua fatura, emitida com o pagamento do checkout registrado na conta da forma de pagamento. Nada é enviado ao cliente por e-mail.

Uma execução aceita no máximo 200 pedidos. Se o período tiver mais, a verificação avisa: execute de novo depois da primeira, ou escolha um período menor.

## O que cada pedido recebe

- A fatura é feita como em **Faturar** no pedido: o cliente e os dados de cobrança do pedido, cada linha como cobrada, o frete e as taxas. Os reembolsos feitos antes da fatura já vêm descontados.
- Ela tem a data de hoje e é numerada na ordem em que os pedidos foram feitos.
- O pagamento é registrado no dia em que o pedido foi pago, no fuso horário da loja, como quando você emite a fatura de um pedido à mão.
- Um pedido nunca é faturado duas vezes. Um pedido faturado nesse meio-tempo, à mão ou por uma regra, é pulado e avisado.

## Por que um pedido não está pronto

| Situação | O que fazer |
|---|---|
| A forma de pagamento não tem conta | Dê uma conta à forma em Configurações ▸ Formas de pagamento e verifique de novo. |
| A conta ainda não está na contabilidade | Inclua a conta na contabilidade e verifique de novo. |
| O pagamento difere da fatura | O valor pago do pedido e o total da fatura não são iguais. Fature o pedido à mão e registre o pagamento. |
| Não pago no checkout | O pedido foi pago depois, por exemplo na entrega ou por transferência. Fature-o à mão e concilie o pagamento. |
| Todos os itens foram reembolsados | Não há nada a faturar. |
| Em um período de IVA declarado ou ano fechado | Veja abaixo. |

Só os pedidos prontos são faturados. Os outros continuam sem fatura.

## Pedidos em um período de IVA declarado

O IVA de uma fatura entra no período em que ela é emitida, então um pedido de um período já declarado colocaria o IVA no período atual. Esses pedidos ficam de fora, a não ser que você marque **Faturar também … pedidos de um período de IVA já declarado ou ano fechado**. Aí o IVA entra no período atual e o pagamento é registrado com a data de hoje.
