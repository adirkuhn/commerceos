<!-- source: 3ca319d246a8 -->
# Mensagens do pacote

O cliente fica sabendo do pacote em cada etapa do caminho, uma vez por pacote e etapa, por e-mail ou WhatsApp, como escolheu ([Preferências de contato do cliente](customer-contact.md)). Cada mensagem tem a transportadora, o código de rastreio e o link de rastreio, e os e-mails seguem a [aparência dos e-mails](email-look.md) da loja.

## As mensagens

Central de mensagens ▸ Modelos tem um modelo pronto por etapa, cada um com sua regra em Automações (gatilho *Pacote chegou a uma etapa*):

| Etapa | Status da transportadora | Regra no início |
|---|---|---|
| Etiqueta de envio criada | etiqueta feita (1, 2) | desligada: a transportadora costuma retirar em poucas horas |
| Pedido enviado (com a transportadora) | entregue, triagem, alfândega (3, 4, 6) | ligada |
| Saiu para entrega | saiu para entrega (5), conforme a transportadora: veja abaixo | ligada |
| Pronto no ponto de retirada | num ponto de retirada (8, 19) | ligada |
| Pedido entregue | entregue, retirado (7, 9) | ligada |
| Problema na entrega | devolvido à loja (10, 11) | ligada |

O status bruto da transportadora decide a etapa. Um pacote num ponto de retirada diz "entregue" como status principal, mas recebe a mensagem de retirada, e "Pedido entregue" quando for retirado.

### Saiu para entrega, conforme a transportadora

O status 5 ("enroute - distribution") não quer dizer o mesmo para toda transportadora, por isso o código de evento da própria transportadora decide:

| Transportadora | "Saiu para entrega" no status 5 | Não no status 5 |
|---|---|---|
| PostNL | o entregador está a caminho (`J05`), e um status sem código (a conexão PostNL direta) | uma entrega perdida (`K70`) |
| DPD | saiu para entrega (`03`) | a caminho após a coleta (`05`), entre depósitos, uma tentativa sem sucesso, de volta ao depósito |
| qualquer outra transportadora | nunca, até seus códigos serem conhecidos | — |

A DPD chega ao status 5 na noite em que coleta o pacote, um dia ou mais antes de entregar. O MyParcel não envia webhook para o `03` da DPD, então um pacote DPD só recebe "Saiu para entrega" quando seu status é lido nesse momento; senão, o cliente recebe "Pedido enviado" e depois "Pedido entregue". Um status 5 que não é saída para entrega não é registrado como avisado, então um posterior ainda envia a mensagem.

A mensagem só diz "hoje" quando a previsão de entrega da transportadora (abaixo) é para hoje; senão, diz que o pacote saiu para entrega e não promete dia.

Os textos vêm em inglês, holandês e português (Brasil); a mensagem vai no idioma do pedido, senão no do cliente (veja [Em que idioma vão as mensagens](customer-contact.md#em-que-idioma-vão-as-mensagens)). Mude os textos ou desligue uma regra como em qualquer modelo.

## Horário previsto de entrega

Quando a transportadora sabe quando espera entregar, "Saiu para entrega" e "Pedido enviado" dizem isso, por e-mail e WhatsApp: *Previsão: entre 17:15 e 19:45*, ou *Previsão: terça-feira, 19 de fevereiro, entre 17:15 e 19:45* quando não é hoje. É sempre uma previsão, nunca uma garantia.

- O CommerceOS pede isso ao MyParcel a cada status (`extra_info=delivery_moment`) e guarda no envio a última janela recebida (início, fim, tipo e fuso horário, em `shipments.delivery_window_*`). Um status posterior sem janela mantém a última. Uma janela ausente ou malformada conta como nenhuma janela, nunca como erro; se o MyParcel recusar a pergunta, o status é lido de novo sem ela, e a mensagem vai sem horário.
- Os horários são os do endereço de entrega: o fuso horário que o MyParcel manda com a janela decide os horários, se é hoje e se a janela já terminou — não o da loja nem o do servidor.
- Uma janela que já terminou fica de fora, e a frase nunca aparece em "Pronto no ponto de retirada", "Pedido entregue" ou "Problema na entrega". Sem janela, as mensagens ficam exatamente como antes: sem frase nem linha vazia.
- Uma janela alterada não envia uma segunda mensagem: cada etapa continua sendo avisada uma vez. A alteração é registrada como `shipping.shipment.delivery_window_changed`.
- O envio do pedido mostra a janela (*Entrega prevista: quarta-feira, 15 de julho, 17:15–19:45*), e a prévia do editor de modelos tem horários de exemplo.
- Seus próprios modelos podem usar as variáveis `delivery_date` (por extenso, no idioma da mensagem, vazia quando é hoje), `delivery_from`, `delivery_until` e `delivery_today` (verdadeira só quando a janela é hoje: coloque qualquer "hoje" numa seção para ela, como no segundo exemplo abaixo). As três primeiras ficam vazias quando não há janela, quando ela já terminou ou quando a etapa não é uma das duas acima; por isso, coloque a frase numa seção que só aparece com horário:

  ```text
  {{#delivery_from}}Previsão: entre {{delivery_from}} e {{delivery_until}}.{{/delivery_from}}
  {{#delivery_today}}Seu pedido chega hoje.{{/delivery_today}}{{^delivery_today}}Seu pedido saiu para entrega.{{/delivery_today}}
  ```

Nem toda transportadora preenche isso, nem a partir do mesmo status: confira `shipments.delivery_window_start` de um pacote PostNL real depois que ele sair.

Os modelos que você nunca editou recebem a frase nova sozinhos, e as palavras de "Saiu para entrega" que só dizem "hoje" com uma janela para hoje; os editados mantêm suas palavras.

## Ponto de retirada

Quando um pacote vai para um ponto de retirada, "Pronto no ponto de retirada" diz qual, por e-mail e WhatsApp: o nome e o endereço do ponto e, no e-mail, um link para o mapa.

- O CommerceOS pega o ponto da resposta da transportadora no status 8, só quando ela tem rua, CEP e cidade. Um centro de triagem ou depósito (a transportadora os nomeia sem endereço) nunca aparece como ponto de retirada.
- A PostNL informa o ponto após uma entrega sem sucesso. A DPD não informa endereço, então a mensagem da DPD mantém o link de rastreio, que mostra onde.
- O ponto fica guardado no envio (`shipments.pickup_point_*`), aparece no envio do pedido e é registrado como `shipping.shipment.pickup_point_changed`.
- Sem ponto, a mensagem fica como antes: sem linha ou título vazio.
- Seus próprios modelos podem usar `pickup_name`, `pickup_address` (numa linha) e `pickup_map_url`, todas vazias quando o ponto não é conhecido ou a etapa é outra:

  ```text
  {{#pickup_name}}{{pickup_name}}, {{pickup_address}}{{/pickup_name}}
  ```

Os modelos que você nunca editou recebem o ponto sozinhos; os editados mantêm suas palavras.

## Histórico da transportadora no pedido

O envio do pedido mostra o histórico do pacote como a transportadora conta, do mais novo ao mais antigo: o que aconteceu, onde (quando a transportadora diz) e quando, no seu horário. Os eventos que a PostNL e a DPD enviam são traduzidos; qualquer outro aparece nas palavras da transportadora (em holandês).

- Cada leitura de status guarda os eventos da transportadora, cada um uma vez (o mesmo código na mesma hora é o mesmo evento).
- A transportadora não avisa eventos que mantêm o status (o *saiu para entrega* da DPD vem no mesmo status de *a caminho*). Por isso, abrir o envio consulta a transportadora antes, no máximo uma vez a cada 2 minutos, e não de novo para um pacote entregue e já lido depois disso. O que ela encontrar conta como uma leitura de status: um status novo, ou o *saiu para entrega* da DPD, envia sua mensagem.
- Uma falha da transportadora nunca trava a página: ela mostra o que está guardado.
- Os e-mails não trazem o histórico: ele logo fica desatualizado. Eles mantêm o link de rastreio.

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
