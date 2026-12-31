<!-- source: 1830e2887b8c -->
# Aparência dos e-mails

Uma cor principal e um logo para todos os e-mails prontos enviados aos clientes (confirmação do pedido, atualizações de status, as [mensagens do pacote](parcel-messages.md), reembolsos, alterações na embalagem, os [e-mails de documentos](document-emails.md)), em todos os idiomas. Central de mensagens ▸ *Aparência dos e-mails* (`/message-center/look`).

## Cor

O cabeçalho e os botões usam a cor principal. Escreva-a como `#rrggbb` (ou escolha-a); qualquer outra coisa é recusada. O texto sobre ela fica branco ou escuro, o que for mais legível (contraste WCAG). *Usar a cor padrão* volta ao cinza-escuro `#1f2937`. O botão do e-mail de orçamento ([responder a um orçamento online](orders.md)) também usa a cor.

## Logo

Um PNG ou JPG, de no máximo 1 MB: vários programas de e-mail não mostram WebP nem SVG. O CommerceOS guarda o arquivo, e os e-mails usam só o endereço que ele forneceu; o logo fica ao lado do nome da loja, com altura fixa (40 px) e o nome como texto alternativo. Sem logo, o cabeçalho mostra só o nome, como antes. Enviar um logo já o salva; *Remover o logo* o tira.

## Prévia

A seção mostra o e-mail pronto "Saiu para entrega" no idioma da loja, com dados de exemplo, a cor que você está testando (antes de salvar) e o logo salvo.

## Modelos

- Sem cor nem logo, os e-mails ficam exatamente como antes, byte a byte.
- Escolhê-los não grava nenhum modelo: um modelo que você nunca editou continua contando como não editado e continua recebendo textos prontos melhores. O layout pronto lê a aparência como as variáveis `brand_color`, `brand_text_color` e `store_logo_url`; seus próprios modelos também podem usá-los.
- Um modelo que você editou mantém a própria aparência (foi escrito com a cor fixa). Use *Restaurar padrão* nele para adotar a aparência da loja, ou coloque as variáveis nele.
- Os modelos feitos no editor visual e os e-mails de estoque para a equipe mantêm a própria aparência por enquanto.

Cada alteração é registrada como `messagecenter.email_look.updated`.
