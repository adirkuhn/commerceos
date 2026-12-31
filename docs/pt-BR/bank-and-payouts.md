<!-- source: a54d25f4882d -->
# Banco, repasses e saldos

Como configurar as contas do banco e dos provedores de pagamento, importar os repasses do Stripe e do Revolut e descobrir por que um saldo está errado. Configuração geral: [configuration.md](configuration.md).

Um **repasse** (*payout*) é o dinheiro que o provedor de pagamento transfere para o seu banco.

## O que os saldos significam

| Conta | Saldo mostrado |
|---|---|
| Banco | O que a contabilidade diz, desde o dia em que ela começa. **Pelo extrato** é a soma das transações importadas. Nenhum dos dois é lido do banco em tempo real. |
| Stripe, Revolut Merchant | Vendas lançadas no provedor, menos tarifas e repasses. É o dinheiro que o provedor ainda deve a você, normalmente alguns dias de vendas. |
| Caixa | O que a contabilidade diz sobre o caixa. |

O **Total** soma todas elas, então um saldo errado em um provedor deixa o total errado.

Uma venda passa pelas contas assim:

```
pedido pago ─► fatura + pagamento ─► Stripe / Revolut Merchant ─► repasse ─► banco
                                                └─► tarifas
```

Se faltar uma dessas etapas, um saldo fica errado.

## 1. Adicionar as contas

Vá em **Banco ▸ Nova conta**:

- sua conta bancária, tipo **Conta bancária**, com o IBAN
- **Stripe**, tipo **Provedor de pagamento**, provedor Stripe
- **Revolut Merchant**, tipo **Provedor de pagamento**, provedor Revolut
- o caixa da loja, tipo **Caixa**

A conta bancária do Revolut Business e o Revolut Merchant são duas contas diferentes. As vendas com cartão vão primeiro para o Revolut Merchant, e depois o Revolut faz o repasse para a conta bancária.

Configure antes o plano de contas, para que cada conta receba uma conta contábil.

## 2. Trazer as transações do banco

**Conexão automática**

1. Ligue **Configurações ▸ Financeiro ▸ Conexões bancárias ▸ Buscar transações nos bancos**.
2. Conecte de uma destas formas:
   - **Enable Banking**, para a maioria dos bancos europeus. Crie um aplicativo em enablebanking.com, adicione a URL de redirecionamento que o CommerceOS mostra, depois digite o ID do aplicativo e envie a chave privada.
   - **Revolut Business**, com uma chave de API que tenha *Accounts: Read* e *Transactions: Read*. Cole a chave em **Banco ▸ Conexões bancárias**.
3. As transações são buscadas uma vez por dia. O acesso pelo Enable Banking expira, muitas vezes depois de 90 ou 180 dias. Você é avisado uma semana antes.

Pelo Enable Banking só entram transações concluídas. Pagamentos com cartão pendentes chegam depois, então o saldo pode ser diferente do que o aplicativo do banco mostra por alguns dias.

A página da conta compara o saldo contabilizado do banco com o seu e mostra a diferença quando eles não batem. Alguns bancos não informam saldo contabilizado, só um saldo disponível ou previsto, que inclui itens pendentes. A página então avisa e mostra os tipos de saldo que o banco informou. Nada é comparado, então uma transação faltando ou duplicada não é apontada para essa conta.

**Arquivos de extrato**

Use **Banco ▸ Importar extrato**. Arquivos CAMT, MT940 e CSV do Revolut são reconhecidos. Para qualquer outro CSV, escolha as colunas uma vez.

## 3. Importar relatórios de repasses

Um relatório de repasses lista as vendas, os reembolsos e as tarifas de cada repasse. Ao importá-lo, o CommerceOS:

- concilia cada repasse com a transação bancária que o recebeu
- lança as tarifas do provedor
- liga as vendas do relatório aos pagamentos no CommerceOS

Um extrato bancário não serve para isso, porque só mostra o valor líquido. Os relatórios do Stripe e do Revolut Merchant podem ser lidos automaticamente. Os de outros provedores são enviados à mão, por exemplo uma vez por mês.

**Stripe, automaticamente**

1. Conecte o Stripe em **Integrações**, se ainda não estiver conectado. O CommerceOS lê os relatórios com a chave dessa conexão.
2. Abra **Banco ▸ Stripe**. Em **Relatórios de repasse**, escolha o dia a partir do qual ler os repasses e clique em **Ler automaticamente**.

O CommerceOS então pede o relatório ao Stripe e o lê como um relatório enviado. Depois disso, lê os dias novos uma vez por dia. Cada relatório começa uma semana antes do fim do anterior, para que um repasse liquidado com atraso ainda seja encontrado. Um primeiro período longo é lido em partes de um mês. **Sincronizar agora** dá o próximo passo na hora. **Parar de ler** desliga a leitura; os repasses já lidos ficam.

Se a seção mostrar que a chave não pode ler relatórios, dê à chave acesso de leitura a relatórios e arquivos no Stripe. Isso é preciso para uma chave restrita. O Stripe só gera esses relatórios com dados reais (*live*).

**Stripe, à mão**

1. Abra o [relatório Payout reconciliation](https://dashboard.stripe.com/reports/reconciliation). Ele exige que os repasses automáticos estejam ligados no Stripe.
2. Escolha o período. Comece cerca de uma semana antes do primeiro repasse de que você precisa, para incluir as vendas dele.
3. Clique em **Download** e escolha **Itemized** e CSV. Não escolha Summary.
4. No CommerceOS, abra **Banco ▸ Stripe ▸ Importar repasses** e escolha o arquivo.

O arquivo precisa ter as colunas `automatic_payout_id`, `automatic_payout_effective_at`, `balance_transaction_id`, `created`, `currency`, `gross`, `fee` e `reporting_category`. Se puder escolher colunas, inclua `payment_intent_id` e `charge_id`: com elas, a ligação com os pedidos é mais confiável.

**Revolut, automaticamente**

1. Conecte o Revolut em **Integrações**, se ainda não estiver conectado. O CommerceOS lê os repasses com a chave da Merchant API dessa conexão.
2. Abra **Banco ▸ Revolut Merchant**. Em **Relatórios de repasse**, confira o dia a partir do qual ler os repasses e clique em **Ler automaticamente**. Se já foram importados repasses antes, o dia já vem como o dia seguinte ao último, para que eles não sejam lidos de novo.

Todo dia o CommerceOS pede ao Revolut os repasses concluídos desde a última leitura e, para cada um, o extrato do repasse. Um repasse só é lançado quando os movimentos somam o valor repassado. **Sincronizar agora** e **Parar de ler** funcionam como no Stripe.

Se a seção mostrar que a chave não pode ler relatórios, dê à chave da Merchant API acesso a repasses e relatórios no Revolut Business.

**Revolut, manualmente**

1. No Revolut Business, exporte em CSV o **Merchant reconciliation statement** (extrato de conciliação) da conta merchant. Comece antes do primeiro repasse de que você precisa.
2. Abra **Banco ▸ Revolut Merchant ▸ Importar repasses** e escolha o arquivo. Não é preciso mapear colunas.

As linhas do Revolut não indicam o repasse. Cada transferência para fora do saldo merchant ("Merchant payout to an internal account") é um repasse. Ela paga todas as vendas e reembolsos desde a transferência anterior. Por isso:

- Um repasse que começou antes do primeiro dia do extrato só está em parte no arquivo. Ele é pulado, e o resultado diz qual é. Exporte um extrato que comece antes para lê-lo.
- As vendas depois da última transferência ainda não foram repassadas. O próximo extrato as lê.
- Pagamentos com cartão no caixa (POS) não têm pedido no CommerceOS. Eles aparecem como "Não tem pagamento correspondente".

**Outros provedores**

1. Exporte do provedor um CSV das transações de vendas (*merchant*). O menu e os nomes das colunas dependem do provedor.
2. Confira se cada linha tem **data, valor, ID do repasse (*payout ID*) e tarifa**. Sem o ID do repasse, o arquivo não pode ser usado.
3. Abra a conta do provedor em **Banco ▸ Importar repasses** e escolha o arquivo.
4. Na primeira vez, escolha o que cada coluna contém. O valor é o da venda antes das tarifas. Se houver uma coluna de tipo, marque-a também, para que reembolsos, chargebacks e tarifas sejam reconhecidos.

**Bom saber**

- Importar o mesmo relatório duas vezes não acrescenta nada.
- Repasses em um exercício fechado ou em um período de IVA já enviado ficam guardados, mas não são lançados. O resultado mostra quais são.
- "Não tem pagamento correspondente" significa que a venda não está lançada na conta desse provedor. Normalmente o pedido não tem fatura, ou o pagamento está em outra conta.

## 4. Criar regras para os repasses

As regras lançam os novos repasses na conta do provedor mesmo antes de você enviar o relatório. Um relatório importado depois aproveita essa conciliação e acrescenta as tarifas.

Vá em **Banco ▸ Regras ▸ Nova regra**. Crie uma regra por provedor:

| Campo | Stripe | Revolut Merchant |
|---|---|---|
| Direção | entrada | entrada |
| Condição | Contraparte contém `STRIPE` | Descrição contém `Merchant payout` |
| Então lance em | a conta Stripe | a conta Revolut Merchant |
| Lançar sozinha na importação | ligado | ligado |

Antes, confira o texto em um repasse real no seu banco: cada banco escreve de um jeito.

As regras só lançam transações importadas depois que a regra foi criada. Para as mais antigas, importe o relatório de repasses ou abra cada transação e concilie à mão.

## 5. Quando um saldo está errado

Compare sempre o mesmo dia e comece pela conta bancária.

| O que você vê | Causa provável | O que fazer |
|---|---|---|
| O banco mostra "sem saldo de abertura: de antes do início da contabilidade" | O extrato tem transações de antes do início da contabilidade que nenhum saldo de abertura cobre | Digite o [saldo de abertura](configuration.md#7-saldo-de-abertura). A página da conta tem um link para ele |
| O banco mostra "ainda não lançado" | Há transações desde o início da contabilidade que não foram lançadas | Concilie-as em **Banco** |
| **Pelo extrato** é diferente do aplicativo do banco | Pagamentos pendentes ou muito recentes, ou uma transação que falta ou está repetida | Espere a próxima busca. Se continuar, compare os saldos de fim de mês com o banco para achar o mês |
| O saldo de um provedor só cresce | Os repasses não estão ligados ao provedor, ou as tarifas não foram lançadas | Importe os relatórios de repasses e crie as regras |
| O saldo de um provedor está negativo | Os repasses foram lançados, mas as vendas não | Procure pedidos sem fatura e vendas lançadas em outro provedor |
| Um provedor está alto demais e outro baixo demais | Vendas lançadas no provedor errado, muitas vezes depois de trocar de maquininha | Veja abaixo |
| A conta transitória (*Tussenrekeningen*) tem um saldo grande | Há transações bancárias sem conciliação | Concilie-as em **Banco** |

### Descobrir quando você trocou de provedor

Se você não sabe em que dia trocou de maquininha, os repasses mostram. Compare, semana a semana, as vendas do caixa com o que cada provedor repassou. Na semana da troca, os repasses de um provedor caem e os do outro sobem mais ou menos o valor das vendas do caixa.

Lembre que um repasse semanal cobre os dias anteriores a ele e que as tarifas deixam os repasses um pouco menores que as vendas.

### Mover pagamentos para o provedor certo

Depois de saber quando você trocou de provedor, mova os pagamentos lançados no errado. Proprietários e administradores abrem **Banco ▸ Mover pagamentos**.

1. Escolha a conta em que os pagamentos estão agora e a conta em que deveriam estar. As duas precisam estar na contabilidade e ter a mesma moeda.
2. Escolha as datas dos pagamentos. Você pode limitar a um canal e a um código de forma de pagamento, a faturas sem pedido (uma importação) ou a números de fatura que começam com um texto, como uma série importada.
3. Clique em **Verificar**. Nada é gravado ainda. Você vê cada pagamento, os dois saldos agora e depois da movimentação, e o dia em que cada mudança entra na contabilidade.
4. Clique em **Mover**. O lançamento de cada pagamento é estornado e feito de novo na outra conta. Valores, faturas, receita e IVA não mudam.

- Um pagamento de um período de IVA já enviado ou de um exercício fechado é movido no primeiro dia aberto, como qualquer correção. A verificação avisa.
- Um pagamento que faz parte de um repasse do provedor nessa conta fica nela e é avisado.
- Pagamentos conciliados com uma transação bancária não ficam em uma conta de provedor, então não aparecem.
- Executar de novo não move nada duas vezes.

### Saldo de abertura depois de enviar o IVA

O CommerceOS recusa um saldo de abertura com data anterior ao início da contabilidade, em um exercício fechado ou em um período de IVA já enviado. Se você já enviou, a primeira data possível é o dia seguinte ao último período enviado. Isso corrige o saldo de hoje, mas os meses anteriores continuam errados. Fale com seu contador antes de fazer isso.

## Rotina mensal

1. Confira se a conexão com o banco continua funcionando.
2. Confira se as contas do Stripe e do Revolut Merchant não mostram erro em **Relatórios de repasse**. Se o Revolut não for lido automaticamente, importe o extrato de conciliação merchant dele.
3. Concilie o que ainda está aberto em **Banco**.
4. Compare cada saldo bancário com o do banco.
5. Confira se os saldos dos provedores equivalem a alguns dias de vendas.
6. Só então envie a declaração de IVA.
