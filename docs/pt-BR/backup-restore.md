<!-- source: b1bf8ccfea03 -->
# Backup e restauração

Um servidor do CommerceOS guarda os dados em quatro lugares. Faça backup dos quatro: uma restauração precisa de todos.

| O quê | Onde | Por que importa |
|---|---|---|
| O banco de dados | Postgres, banco `POSTGRES_DB` (padrão `commerceos`) | Todo registro: pedidos, estoque, faturas, a contabilidade |
| Imagens dos produtos | Bucket do MinIO `S3_BUCKET` (padrão `product-media`) | Fotos dos produtos, as imagens da loja |
| Documentos privados | Bucket do MinIO `S3_PRIVATE_BUCKET` (padrão `commerceos-documents`) | Faturas de compra, recibos, comprovantes de repasse |
| O `.env` da pasta de implantação | `/var/www/commerceos/.env` | Acima de tudo o `INTEGRATIONS_ENCRYPTION_SECRET` |

O `INTEGRATIONS_ENCRYPTION_SECRET` criptografa as chaves guardadas de toda conexão (WooCommerce, Bol, MyParcel, PostNL, bancos, provedores de IA). Um banco restaurado sem o mesmo segredo funciona, mas toda conexão precisa ser configurada de novo. Guarde uma cópia do `.env` fora do servidor, por exemplo em um gerenciador de senhas.

O NATS (o volume `nats_data`) não precisa de backup. Os eventos esperam na caixa de saída do banco até serem publicados, e todo consumidor pula um evento que já tratou.

## Fazer o backup

Rode isto na pasta de implantação, `/var/www/commerceos`, com um usuário do grupo `docker`. Troque `commerceos` pelo seu `POSTGRES_USER` e `POSTGRES_DB` se você os mudou.

1. **Banco de dados**, no formato próprio do Postgres (compactado, restaurável tabela por tabela):
   ```bash
   docker exec postgres pg_dump -U commerceos -Fc commerceos > commerceos-$(date +%F).dump
   ```
2. **Os dois buckets**, com o cliente do MinIO (`mc`), aqui com um alias `backup` apontando para o seu MinIO:
   ```bash
   mc mirror --overwrite backup/product-media ./product-media
   mc mirror --overwrite backup/commerceos-documents ./commerceos-documents
   ```
3. **`.env`**: copie uma vez, e de novo sempre que mudá-lo.

Copie os resultados para fora do servidor. Rode os passos 1 e 2 todo dia, por exemplo pelo cron, e guarde vários dias.

Um backup feito com a loja funcionando é consistente para o banco (o `pg_dump` lê um único instantâneo). Um arquivo incluído entre o dump e o espelhamento fica no bucket mas ainda não no banco, o que não faz mal.

## Restaurar

No mesmo servidor ou em um novo, configurado como em [Implantação](deploy.md).

1. **Pare o app** para nada gravar durante a restauração:
   ```bash
   cd /var/www/commerceos
   docker compose stop backend relay scheduler webhook-processor webhook-forwarder
   ```
2. **Só em um servidor Postgres novo:** crie antes o papel do app. Um dump não guarda papéis, e a migração que o cria já rodou no dump. Use o `APP_DB_PASSWORD` do `.env`:
   ```bash
   docker exec -i postgres psql -U commerceos -d postgres -c "CREATE ROLE commerceos_app LOGIN NOSUPERUSER NOBYPASSRLS PASSWORD 'a-senha-do-app'"
   ```
3. **Banco de dados:** restaure. `--clean` remove antes o que já existe:
   ```bash
   docker exec -i postgres pg_restore -U commerceos -d commerceos --clean --if-exists < commerceos-2026-12-28.dump
   ```
4. **Buckets:** espelhe de volta:
   ```bash
   mc mirror --overwrite ./product-media backup/product-media
   mc mirror --overwrite ./commerceos-documents backup/commerceos-documents
   ```
5. **`.env`:** volte o do backup, com o mesmo `INTEGRATIONS_ENCRYPTION_SECRET`.
6. **Suba de novo** com a versão que fez o backup, ou uma mais nova: `./deploy.sh <versão>`. O `migrate` roda primeiro, aplica as migrações mais novas e define a senha do papel do app.

Depois entre e confira alguns pedidos recentes, o PDF de uma fatura e uma imagem de produto.

## Teste o seu backup

Um backup que nunca foi restaurado é um palpite. De vez em quando restaure um em um servidor de teste e confira como no último passo.
