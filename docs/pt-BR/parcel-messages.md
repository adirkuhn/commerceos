<!-- source: 21052470bb12 -->
# Mensagens do pacote

O cliente fica sabendo do pacote em cada etapa do caminho, uma vez por pacote e etapa, por e-mail ou WhatsApp, como escolheu ([Preferências de contato do cliente](customer-contact.md)). Cada mensagem tem a transportadora, o código de rastreio e o link de rastreio.

## As mensagens

Central de mensagens ▸ Modelos tem um modelo pronto por etapa, cada um com sua regra em Automações (gatilho *Pacote chegou a uma etapa*):

| Etapa | Status da transportadora | Regra no início |
|---|---|---|
| Etiqueta de envio criada | etiqueta feita (1, 2) | desligada: a transportadora costuma retirar em poucas horas |
| Pedido enviado (com a transportadora) | entregue, triagem, alfândega (3, 4, 6) | ligada |
| Saiu para entrega | entrega hoje (5) | ligada |
| Pronto no ponto de retirada | num ponto de retirada (8, 19) | ligada |
| Pedido entregue | entregue, retirado (7, 9) | ligada |
| Problema na entrega | devolvido à loja (10, 11) | ligada |

O status bruto da transportadora decide a etapa. Um pacote num ponto de retirada diz "entregue" como status principal, mas recebe a mensagem de retirada, e "Pedido entregue" quando for retirado.

Os textos vêm em inglês, holandês e português (Brasil); a mensagem vai no idioma do pedido, senão no do cliente (veja [Em que idioma vão as mensagens](customer-contact.md#em-que-idioma-vão-as-mensagens)). Mude os textos ou desligue uma regra como em qualquer modelo.

## Nunca duas vezes, nunca para trás

- Uma mensagem por pacote e etapa. Um webhook repetido da transportadora, a verificação de hora em hora ou uma atualização manual nunca a enviam de novo.
- Uma etapa anterior a uma já avisada não envia nada: nada de "com a transportadora" depois de "entregue".
- Quando a verificação de hora em hora encontra o pacote várias etapas adiante, só a mais nova é avisada.
- Um pedido com dois pacotes recebe as mensagens de cada pacote, cada uma com o próprio código e link.
- Pacotes já a caminho quando isto foi ligado contam a etapa atual como avisada.

## Pedidos WooCommerce e Bol

Um canal de vendas que avisa os próprios clientes sobre o pacote fica de fora, para ninguém receber duas vezes:

- Pedidos do **Bol** nunca recebem estas mensagens: o Bol avisa os clientes dele.
- Pedidos do **WooCommerce** só recebem quando você liga Central de mensagens ▸ Automações ▸ *Mensagens para pedidos WooCommerce* ▸ *Enviar as mensagens do pacote também para pedidos WooCommerce*. Começa desligado, então a loja mantém o comportamento de hoje até escolher.

As regras mostram isso como a condição *channel_tells_customer = false*.

## O que mudou

Antes, só "Pedido enviado" era um padrão (só por e-mail), e um texto fixo em inglês ia pelo WhatsApp na entrega, com outro a cada mudança de status do pedido. Esses textos fixos não existem mais; as mensagens de WhatsApp agora vêm destes modelos, no idioma do cliente, e só para quem escolheu WhatsApp e confirmou o número. Uma regra "Pedido enviado" sem mudanças passou para o novo gatilho.
