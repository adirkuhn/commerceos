<!-- source: f3e180124f22 -->
# Solução de problemas

Sintoma, causa provável, o que fazer. Para saldos que parecem errados, veja [Banco, repasses e saldos](bank-and-payouts.md#5-quando-um-saldo-está-errado).

## Entrar

| Sintoma | Causa provável | O que fazer |
|---|---|---|
| Depois de entrar no lm2 você volta desconectado, ou toda página diz que você não entrou | O `JWT_SECRET` do `.env` não é o `JWT_SECRET` do lm2 | Use o mesmo valor nos dois e reinicie o backend |
| O botão de entrar vai para a página errada | `VITE_LM2_LOGIN_URL` ou `VITE_LM2_CALLBACK_PATH` estão errados | Corrija no `.env` e reinicie o frontend |

## Depois de uma versão nova

| Sintoma | Causa provável | O que fazer |
|---|---|---|
| O `deploy.sh` diz que a versão nova falhou e a anterior volta a rodar | Uma migração falhou, ou um serviço não subiu | `docker compose logs migrate`, depois `docker compose logs backend`. Corrija a causa e publique de novo |
| Um serviço não sobe com "is required" | Falta um valor no `.env` | Compare o `.env` com o `deploy/prod/.env.example` da versão |

## Conexões

| Sintoma | Causa provável | O que fazer |
|---|---|---|
| Toda conexão pede as chaves de novo | O `INTEGRATIONS_ENCRYPTION_SECRET` mudou | Volte o valor antigo do seu backup ([Backup e restauração](backup-restore.md)). Sem ele, conecte cada uma de novo |
| A loja virtual recusa o CommerceOS (401 ou 403) e o estoque ou os pedidos param de sincronizar | A chave foi revogada, ou um firewall no servidor da loja (como o CrowdSec) bloqueia o servidor do CommerceOS | Confira a chave em **Integrações**. Peça à hospedagem da loja para liberar o endereço do servidor do CommerceOS. As atualizações que falharam são enviadas de novo por uma tarefa agendada quando a loja responder |
| Falta um pedido da loja virtual | O webhook não chegou ou falhou | Veja em **Webhooks** e **Histórico de sincronização** |
| Uma linha do pedido não tem produto | O SKU dela não está ligado a um produto | Ligue-o em **SKUs não vinculados** |

## Trabalho em segundo plano

| Sintoma | Causa provável | O que fazer |
|---|---|---|
| Algo que deveria seguir uma ação não aconteceu (uma mensagem, uma atualização de estoque, um lançamento) | O evento dele falhou depois de várias tentativas | Abra **Dead letters**, leia o erro, corrija a causa e tente o evento de novo |
| Uma tarefa diária não rodou | Ela está desligada ou falhou | Veja em **Tarefas agendadas** |

## Arquivos e imagens

| Sintoma | Causa provável | O que fazer |
|---|---|---|
| As imagens dos produtos não aparecem | O `S3_PUBLIC_BASE_URL` está errado, ou o bucket não permite leitura pública | Abra o endereço de uma imagem no navegador para ver qual dos dois |
| Enviar um documento falha | O bucket privado não existe, ou `S3_PRIVATE_BUCKET` é igual a `S3_BUCKET` | Crie o bucket e coloque o nome dele no `.env` |
