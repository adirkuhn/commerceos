<!-- source: bc00a373c400 -->
# Documentação do CommerceOS

O CommerceOS é a retaguarda de uma loja multicanal: pedidos, estoque, compras, envio, faturas e contabilidade em um só lugar.

## Usar o CommerceOS

- [Glossário](glossary.md): SKU, lote, conta contábil, conta de provedor, repasse, conta transitória
- [Configuração](configuration.md): configurar uma loja, passo a passo
- [Banco, repasses e saldos](bank-and-payouts.md): contas bancárias, repasses do Stripe e do Revolut e saldos errados
- [Orçamentos, pedidos de venda e reembolsos](orders.md): do orçamento ao pedido, devolver reembolsos, notas de crédito (em inglês)
- [Alterações na embalagem](packing-changes.md): reembolsos, itens adicionados, a fatura e a mensagem ao cliente
- [Faturar pedidos antigos](past-order-invoices.md): faturar de uma vez os pedidos pagos de antes de uma regra de pedidos, com o pagamento
- [Alertas de estoque](stock-alerts.md): um e-mail à equipe quando um produto fica com estoque baixo ou sem estoque, uma vez por queda
- [E-mails de documentos e de conta](document-emails.md): faturas, notas de crédito, lembretes, orçamentos, confirmações de pedido, acesso, newsletter, troca de e-mail e link do WhatsApp com os seus modelos da Central de mensagens, os assuntos dos modelos, e o texto próprio de um fluxo
- [Mensagens de reembolso](refund-messages.md): um e-mail por reembolso, total ou parcial, com a nota de crédito quando emitida
- [Mensagens do pacote](parcel-messages.md): um e-mail ou WhatsApp por pacote e etapa, da etiqueta à entrega
- [Aparência dos e-mails](email-look.md): a cor e o logo da loja em todos os e-mails prontos aos clientes
- [Preferências de contato do cliente](customer-contact.md): atualizações de envio por e-mail ou WhatsApp, números confirmados, histórico de contato
- [Imagens dos produtos no WooCommerce](woocommerce-images.md): quais imagens e categorias cada produto do WooCommerce recebe, e o que uma sincronização muda

## Contabilidade

- [Contabilidade](bookkeeping/README.md): todos os guias de contabilidade (em inglês)
- [Declaração de IVA](bookkeeping/vat-return.md): a declaração de cada período, seus quadros e registros, envio, correções, ICP e OSS (em inglês)
- [A classificar](bookkeeping/to-classify.md): a conta transitória zerada (em inglês)
- [Sócios](bookkeeping/owners.md) e [imposto de renda](bookkeeping/income-tax.md): sócios, a divisão do lucro e os valores das declarações (em inglês)
- [Importação do Moneybird](bookkeeping/moneybird-import.md): trazer uma administração do Moneybird para a contabilidade (em inglês)

## Manter o servidor

- [Implantação](deploy.md): instalar, publicar versões e voltar atrás
- [Backup e restauração](backup-restore.md): o banco de dados, os dois buckets e o segredo de criptografia
- [Solução de problemas](troubleshooting.md): sintoma, causa provável, o que fazer

## Desenvolvimento

- [Visão geral do projeto](PROJECT_OVERVIEW.md): o que existe e como se encaixa (um retrato com data)
- [Arquitetura da loja virtual](storefront-architecture.md)
- [Eventos](events.md): todos os eventos que o CommerceOS publica
- [Traduções](i18n.md): como os textos são traduzidos
- [Roteiro de inteligência](intelligence-roadmap.md)

Os guias das outras partes estão planejados na [#331](https://github.com/adirkuhn/commerceos/issues/331).

## Escrever documentação

As páginas são arquivos Markdown em `docs/`. A versão em português do Brasil tem o mesmo nome em `docs/pt-BR/`; uma página sem tradução aparece em inglês no site.

A primeira linha de uma tradução registra a versão em inglês de que ela foi feita: `<!-- source: … -->`. Depois de atualizar uma tradução, rode `npm run check` em `docs-site/` e coloque ali o valor mostrado.

Para ver o site no seu computador, rode `npm ci && npm run dev` em `docs-site/`.
