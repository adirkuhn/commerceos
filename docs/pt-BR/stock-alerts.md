<!-- source: 8b0f79753b1d -->
# Alertas de estoque

Sua equipe recebe um e-mail quando um produto fica com estoque baixo ou sem estoque. Central de mensagens ▸ Modelos tem dois modelos prontos, *Produto com estoque baixo* e *Produto sem estoque*, cada um com sua regra em Automações, enviados aos destinatários de e-mail de **Estoque** em Configurações ▸ Notificações e aos destinatários extras da regra. Todo envio fica em Central de mensagens ▸ Enviadas.

## Quando vão

O estoque de um produto é o total de todos os SKUs e armazéns, o mesmo total dos filtros Baixo e Sem estoque da lista de produtos.

| Alerta | Vai quando o estoque |
|---|---|
| Estoque baixo | cai até a linha de estoque baixo do produto ou abaixo, ainda acima de 0 |
| Sem estoque | cai para 0 ou menos |

A linha de estoque baixo é a do próprio produto, senão a da loja (nas Configurações). Uma linha 0 significa que o produto nunca fica baixo.

- Um alerta vai uma vez, quando o estoque cruza a linha. Enquanto continua abaixo, nada mais vai.
- Vai de novo só depois que o estoque voltou acima daquela linha: reposto acima da linha baixa para "baixo", acima de 0 para "sem estoque".
- Uma queda direta do normal para 0 envia só "sem estoque". Reposto de 0 para uma quantidade ainda abaixo da linha baixa não envia nada.
- Produtos arquivados nunca alertam.
- A mesma mudança avisada duas vezes, ou uma sincronização que muda muitos produtos de uma vez, nunca envia o mesmo alerta duas vezes.
- Produtos já baixos ou sem estoque quando isto foi lançado contam como avisados: não alertam todos de uma vez. Um produto criado depois alerta a partir da segunda mudança de estoque.

## O que o e-mail mostra

O nome do produto, o SKU cujo estoque mudou, a foto, a quantidade em estoque, a linha de estoque baixo e um botão para abrir o produto. Os modelos podem usar `product_name`, `sku`, `image_url`, `quantity`, `threshold` e `product_url`.
