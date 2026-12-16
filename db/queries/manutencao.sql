-- Recalculo das views gerenciais (internal/db/view_refresh.go).
--
-- O REFRESH em si nao esta aqui: o nome do schema nao pode ser parametro, e o
-- sqlc nao gera SQL com identificador dinamico. Tudo o que cerca o REFRESH esta.

-- Vale so ate o fim da transacao (terceiro argumento true), como um SET LOCAL.
-- Nunca vaza para a proxima consulta que reaproveitar a conexao do pool.
-- name: DefinirParametroLocal :exec
SELECT set_config(sqlc.arg('nome')::text, sqlc.arg('valor')::text, true);

-- Trava global: um recalculo por vez no servidor inteiro. Solta sozinha no fim da
-- transacao, inclusive se a conexao cair.
-- name: TravarRecalculo :exec
SELECT pg_advisory_xact_lock(sqlc.arg('chave')::bigint);

-- name: ViewEstaPopulada :one
SELECT c.relispopulated::boolean AS populada
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = sqlc.arg('schema_nome')::text
  AND c.relname = sqlc.arg('view_nome')::text
  AND c.relkind = 'm';

-- Vale enquanto a conexao existir (terceiro argumento false), como um SET.
-- name: DefinirParametroSessao :exec
SELECT set_config(sqlc.arg('nome')::text, sqlc.arg('valor')::text, false);
