<!-- source: 76751d4cd381 -->
# Alterações na embalagem

Ao separar ou embalar um pedido, a equipe pode reembolsar um item que falta, substituí-lo ou adicionar um item que não foi pedido. Esta página explica o que cada alteração faz com o dinheiro, a fatura e a mensagem ao cliente.

## Adicionar um item

Na página de embalagem, **Adicionar item** abre um painel. Escaneie o produto ou digite o SKU, o código de barras ou o nome. Um código que corresponde exatamente escolhe o produto. Caso contrário, os produtos encontrados são listados.

Depois escolha:

- **Brinde**: o item vai na caixa de graça.
- **Novo item**: o item é cobrado. O preço começa pelo valor de venda de hoje: o preço promocional enquanto a promoção vale, senão o preço normal. Você pode alterá-lo.

Um novo item com preço 0 entra como brinde. O botão então mostra **Adicionar grátis**.

Os itens adicionados aparecem em **Adicionado à caixa**, com foto, SKU, quantidade e preço (ou Grátis). Você pode remover um até terminar a embalagem.

## Reembolsos e itens adicionados juntos

Quando o mesmo pedido tem itens reembolsados e itens adicionados com preço, os itens adicionados são descontados do reembolso. O cliente recebe a diferença de volta.

Exemplo: três itens no valor de €10,41 são reembolsados e um pote de €7,99 é adicionado. O cliente recebe €2,42 de volta.

- **Os itens adicionados custam menos que o reembolso.** O restante é devolvido como sempre: automaticamente pelo meio de pagamento ou manualmente.
- **Custam o mesmo ou mais.** Nada é devolvido. O reembolso aparece como **Pago com os itens adicionados**.
- **Custam mais.** Nada é cobrado automaticamente. A fatura fica aberta pela diferença, mostrada como **Ainda falta pagar**.

Brindes e itens enviados sem estoque não mudam nada.

Com vários reembolsos, o desconto é dividido entre eles na proporção do valor de cada um, até o centavo.

A tela de revisão mostra esses valores antes de terminar: itens reembolsados, itens adicionados com preço, a devolver e ainda falta pagar.

## A fatura

- **A fatura ainda é um rascunho** (o caso normal durante a embalagem): ela é refeita a partir do pedido. Os itens reembolsados saem e os itens adicionados entram. O pagamento do cliente no checkout e o reembolso devolvido a quitam.
- **O rascunho foi editado à mão**: as linhas ficam como estão. Um reembolso marca a fatura para revisão.
- **A fatura já foi emitida**: ela nunca muda. Um reembolso recebe uma nota de crédito. Um item adicionado no lugar do reembolso entra nessa nota de crédito como linha positiva, com o próprio IVA, enquanto a nota continuar abaixo de zero. Um reembolso de 10,41 com um item de 7,99 adicionado gera uma nota de crédito de −2,42, que é o dinheiro devolvido.
- **Os itens adicionados custam o mesmo que o reembolso ou mais**, ou nenhum reembolso tem nota de crédito em rascunho, ou essa nota foi editada à mão: nenhum documento muda. A loja recebe uma notificação, com link para o pedido, para faturar os itens à mão. Excluir a nota de crédito em rascunho faz o mesmo com os itens que estavam nela.

Um reembolso guarda dois valores: o valor dos itens, que a fatura ou a nota de crédito usa, e o dinheiro devolvido, que é o que o meio de pagamento envia.

## Embalagem aberta quando o pedido é enviado

A leitura da transportadora pode marcar um pedido como enviado enquanto a embalagem ainda está aberta. Quando essa embalagem tem alterações pendentes (um reembolso, uma substituição, um item adicionado), o pedido fica na fila de embalagem, marcado **Enviado – concluir embalagem**, e a página do pedido avisa com um link para a embalagem aberta. Abra e conclua: as alterações são aplicadas nesse momento, nunca sozinhas. Um pedido enviado sem alterações pendentes sai da fila, e uma nova embalagem não pode começar num pedido enviado.

## A mensagem ao cliente

A mensagem da embalagem lista os itens adicionados com o preço. Ela mostra o desconto e o valor devolvido, ou o que ainda falta pagar. Nunca promete um reembolso de €0,00.

Se você nunca editou os modelos de mensagem da embalagem, eles recebem os novos textos uma vez. Os modelos que você editou mantêm suas palavras. Neles, a variável `refund_total` passa a ser o valor devolvido.

As novas variáveis dos modelos são:

| Variável | O que é |
|---|---|
| `refund_total` | O valor devolvido |
| `refund_due` | O mesmo, mas vazio quando nada é devolvido |
| `refunded_total` | O valor dos itens reembolsados |
| `added_total` | Os itens adicionados com preço |
| `added_due` | O mesmo, mas vazio quando não há nenhum |
| `still_to_pay` | O que o cliente ainda deve; vazio quando nada |
| `extra_items[].price` | O preço de um item adicionado; vazio quando é grátis |

Use as vazias em um bloco, para o texto aparecer só quando houver valor:

```text
{{#still_to_pay}}Ainda falta pagar: {{still_to_pay}}{{/still_to_pay}}
```
