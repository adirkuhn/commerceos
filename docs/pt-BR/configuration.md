<!-- source: 2a23506dd0db -->
# Configurar o CommerceOS

Este guia leva uma loja nova de uma instalação vazia até vendas, estoque, banco e contabilidade funcionando. Siga os passos em ordem: os últimos usam o que os primeiros configuram.

- Instalar o servidor e suas variáveis de ambiente: [deploy.md](deploy.md).
- Contas bancárias, repasses do Stripe e do Revolut e saldos errados: [bank-and-payouts.md](bank-and-payouts.md).

A maioria das configurações só pode ser alterada por um proprietário ou administrador. **Configurações ▸ Empresa ▸ Configuração inicial** mostra quais dos passos principais estão prontos.

## Antes de começar

Tenha em mãos:

- dados da empresa: razão social, endereço, número de IVA, número KVK e IBAN
- o dia em que a contabilidade começa no CommerceOS, sempre o primeiro dia de um mês
- o saldo de cada conta bancária, caixa e provedor de pagamento no início desse dia
- quais declarações de IVA você já enviou por outro sistema
- as chaves de API dos serviços que quer conectar

**Decida primeiro a data de início.** O saldo de abertura tem a data desse dia. Depois que uma declaração de IVA é marcada como enviada no CommerceOS, o período dela fica bloqueado e o saldo de abertura não pode mais ter uma data dentro dele.

## 1. Servidor

As variáveis de ambiente guardam só a infraestrutura: banco de dados, armazenamento, domínios e segredos. Todo o resto se configura no painel. A lista completa, com comentários, está em [`deploy/prod/.env.example`](../../deploy/prod/.env.example).

| Variável | Observação |
|---|---|
| `JWT_SECRET` | Tem que ser igual ao segredo do servidor de identidade, senão ninguém consegue entrar. |
| `INTEGRATIONS_ENCRYPTION_SECRET` | Criptografa as chaves de API e senhas salvas. Faça backup e nunca troque: um valor novo torna ilegíveis todas as chaves salvas. |
| `S3_BUCKET`, `S3_PRIVATE_BUCKET` | Têm que ser dois buckets diferentes. Os arquivos do primeiro são públicos; faturas e recibos vão para o segundo. |
| `HTTP_PORT` | Tem que ser `80` em produção. |

## 2. Empresa

Em **Configurações ▸ Empresa**:

1. **Empresa**: razão social, endereço, número de IVA, número KVK e IBAN. Esses dados são impressos nas faturas.
2. **Localização**: escolha o fuso horário e salve. Até lá, as datas seguem o UTC, e um pagamento tarde da noite pode cair no dia errado. Defina também a moeda, o formato de data e o idioma.
3. **Módulos**: ligue o que a loja usa. Um módulo desligado sai do menu, mas os dados ficam guardados. Cada módulo diz de quais outros precisa; o Financeiro, por exemplo, precisa de Faturas.
4. **Remetentes** (opcional): outros nomes comerciais com que seus documentos são enviados.
5. **Aparência** (opcional): o visual do painel.

## 3. Usuários

Em **Usuários e funções**, dê uma função a cada pessoa. Por padrão, usuários podem ver, mas não alterar nada. Para permitir alterações específicas, coloque a pessoa em um grupo com essas permissões.

## 4. E-mail e documentos

1. **Configurações ▸ Canais e integrações ▸ Integrações**: conecte o e-mail com o servidor SMTP, a porta, o usuário, a senha e o endereço do remetente.
2. **Configurações ▸ Vendas e documentos ▸ Layouts de documentos**: adicione seu logotipo e confira os layouts de orçamento, pedido e fatura.
3. **Configurações ▸ Conta ▸ Notificações**: escolha o que aparece no sino, o que vai por e-mail e para quem.

## 5. IVA e plano de contas

Em **Configurações ▸ Financeiro**:

1. **IVA**: escolha o país e importe os códigos de IVA dele. Diga se os preços de produtos que você digita incluem IVA.
2. **Plano de contas**: comece pelo plano padrão do seu país ou comece vazio, só com as contas de que a contabilidade precisa. Pergunte ao seu contador o que ele prefere.
3. **Contabilidade**:
   - **Início da sua contabilidade**: o mês em que ela começa. Só o proprietário pode alterar. Documentos com data anterior ficam guardados, mas não são lançados.
   - **O exercício começa em** e **Declaração de IVA** (mensal ou trimestral).
   - **Registrado no balcão único (OSS)**, se for o seu caso.
   - **Usos das contas**: em qual conta contábil cada uso é lançado. Confira aqui as tarifas de pagamento, se você usa Stripe ou Revolut.
   - **Estoque na contabilidade** (opcional): lança o valor do estoque a partir de uma data.
4. **Taxas de câmbio** (opcional): digite as taxas ou use as do Banco Central Europeu.

Se você enviou por outro programa declarações de IVA de períodos depois da data de início, abra **Contabilidade ▸ Declarações de IVA ▸ Enviadas antes do CommerceOS…** e marque-as, para que não apareçam mais como pendentes. Antes disso, digite o saldo de abertura (passo 7).

## 6. Banco e contas de pagamento

Em **Banco**, adicione uma conta para cada lugar onde está o seu dinheiro: cada conta bancária, o caixa e cada provedor de pagamento, como Stripe ou Revolut Merchant. Depois conecte o banco ou importe extratos.

Passos e cuidados: [bank-and-payouts.md](bank-and-payouts.md).

## 7. Saldo de abertura

**Faça isto antes de marcar uma declaração de IVA como enviada no CommerceOS.**

Abra **Contabilidade ▸ Saldo de abertura**. Use como data o dia em que a contabilidade começa e digite o que você tinha e devia nesse dia:

- cada conta bancária e o caixa
- o dinheiro que o Stripe ou o Revolut ainda devia a você
- quanto cada cliente devia a você e quanto você devia a cada fornecedor, uma linha por cliente ou fornecedor
- a contrapartida, normalmente o patrimônio líquido, para que débito e crédito fiquem iguais

Use os valores dos extratos do banco ou do balanço de fechamento do seu contador, não a soma das transações importadas: basta faltar uma transação para essa soma ficar errada.

O formulário da conta em **Banco** também tem um saldo de abertura. Em uma conta ligada a uma conta contábil, ele só muda o valor **Pelo extrato**. A contabilidade usa o desta página.

Salvar de novo substitui o saldo de abertura. O antigo é estornado, não apagado.

## 8. Formas de pagamento

Em **Configurações ▸ Financeiro ▸ Formas de pagamento**, escolha para onde vai o dinheiro de cada código de pagamento. Um código só aparece depois que um pedido o usou, então volte aqui quando chegarem os primeiros pedidos.

- Pagamentos com cartão e iDEAL na loja virtual vão para o provedor que os processa, não para a conta bancária.
- Pagamentos no caixa da loja vão para o provedor da maquininha de cartão, e dinheiro vivo vai para a conta de caixa.
- Transferência bancária e pagamento na entrega são "Não pago no checkout".

O pagamento de um pedido cuja forma de pagamento não tem destino não é registrado na fatura.

**Quando trocar de maquininha ou de provedor, mude este destino no mesmo dia.** Ele vale para os pagamentos registrados dali em diante. Os já registrados continuam na conta antiga, e ainda não há uma ação em massa para movê-los ([#325](https://github.com/adirkuhn/commerceos/issues/325)).

## 9. Faturas

Em **Configurações ▸ Vendas e documentos ▸ Fluxos**:

1. Confira o formato do número da fatura, o prazo de pagamento, o texto de pagamento e o e-mail.
2. Adicione uma **regra pedido → fatura** para faturar pedidos automaticamente. Escolha os canais, as formas de pagamento e o status do pedido, e depois:
   - **Criar e emitir a fatura**
   - **Registrar o pagamento quando o pedido estiver pago**, para que a venda seja lançada na conta do provedor
   - **Enviar por e-mail ao cliente**, se quiser

Confira se toda forma de pagamento que você usa está coberta por uma regra. Sem fatura, a venda não entra na contabilidade e o saldo do provedor fica baixo demais.

Uma regra só vale para pedidos feitos depois que ela foi ligada. Pedidos mais antigos precisam ser faturados um a um ([#326](https://github.com/adirkuhn/commerceos/issues/326)).

## 10. Depósito e envio

1. **Depósitos**: adicione pelo menos um antes de importar produtos, porque o estoque importado é colocado em um depósito.
2. **Configurações ▸ Armazém ▸ Regras de estoque**: sincronização de estoque, alertas de validade e nível de estoque baixo.
3. **Configurações ▸ Armazém ▸ Expedição**: ler cada item na separação ou trabalhar com uma lista.
4. Conecte o MyParcel ou o PostNL em **Integrações**.
5. **Configurações ▸ Armazém ▸ Envio**: provedor padrão, endereço do remetente e endereço de devolução.
6. **Configuração de envio**: qual transportadora e qual provedor cada método de envio usa.

## 11. Canais de venda

Conecte-os em **Integrações** e depois configure cada um em **Canais de venda**.

| Serviço | Do que você precisa |
|---|---|
| WooCommerce | Aprovar o acesso na sua loja ou criar uma chave da API REST em WooCommerce ▸ Settings ▸ Advanced ▸ REST API |
| Bol | Credenciais do portal Retailer API da Bol e o seu ID de operador econômico da UE |
| Stripe | Chave secreta em Stripe ▸ Developers ▸ API keys |
| Revolut | Chave da Merchant API do Revolut Business |
| WhatsApp | Seu próprio servidor Evolution API. É um gateway não oficial, não a WhatsApp Business API |

As conexões do Stripe e do Revolut servem para links de pagamento. A conexão do Stripe também lê os relatórios de repasses do Stripe, configurados na conta Stripe em **Banco** ([bank-and-payouts.md](bank-and-payouts.md)).

Ao conectar o Stripe ou o Revolut, o CommerceOS cria o webhook no provedor com a chave e salva o segredo de assinatura, para que os pagamentos sejam confirmados na hora. A chave precisa de permissão para gerenciar webhooks: no Stripe, uma chave restrita precisa de acesso de escrita a Webhook Endpoints; no Revolut, a chave precisa da permissão Webhooks. Sem ela, a etapa de conexão avisa e mostra a URL para registrar manualmente, colando de volta o segredo de assinatura. Para uma conexão feita antes, abra o botão **Webhook** dela em **Integrações** e clique em **Configurar automaticamente**. Isso substitui um webhook registrado manualmente para o mesmo endereço.

Para o WooCommerce, também:

1. Defina a moeda da loja e o depósito padrão, e então importe os produtos.
2. Confira o código de IVA ligado a cada classe de imposto do WooCommerce.
3. Configure o segredo do webhook, para que as mudanças cheguem na hora.
4. Defina os horários de sincronização. Pedidos são só importados, nunca enviados de volta.

## 12. Outras configurações

| Configuração | Uso |
|---|---|
| Financeiro ▸ Documentos por e-mail | Lê faturas e recibos de uma caixa de e-mail IMAP e os coloca em **Recebidos**. Use uma caixa separada: o e-mail lido é marcado como lido e movido. |
| Canais e integrações ▸ Consultas | Verificação do número de IVA (VIES) e busca no KVK. O KVK exige sua própria chave de API. |
| Canais e integrações ▸ Integrações ▸ IA | Usada para ler documentos de compra, interpretar mensagens do WhatsApp e no assistente. O texto deles vai para o provedor que você escolher. |
| Dados e importação ▸ Campos personalizados | Campos extras em contatos e documentos. |
| Conta ▸ App de celular | Conecta um celular com um código QR. |

## Mudar do Moneybird

Use **Configurações ▸ Dados e importação ▸ Importar do Moneybird**. Você precisa de um token de API pessoal do Moneybird.

1. Termine antes os passos 2 e 5 e defina o início da contabilidade.
2. Rode a importação. Ela trabalha em segundo plano, e os registros que já entraram são ignorados quando você a roda de novo.
3. **Confira em qual conta estão os pagamentos importados.** Compare as vendas de cada provedor, por mês, com os repasses dele. Os pagamentos podem estar no provedor errado, por exemplo depois de uma troca de maquininha.
4. Digite o saldo de abertura e compare o saldo do banco com o do próprio banco.
5. Só então marque ou envie as declarações de IVA.

## Conferência final

- [ ] A configuração inicial está completa
- [ ] Toda forma de pagamento tem um destino para o dinheiro
- [ ] O saldo de abertura foi digitado
- [ ] Cada saldo bancário é igual ao do próprio banco no mesmo dia
- [ ] Um pedido de teste recebe uma fatura, com o pagamento na conta certa
- [ ] Os próximos repasses do Stripe e do Revolut são conciliados
