# Plano de performance do sync

Data: 15/12/2026. Situação: **aprovado**.

| Etapa | Situação |
|---|---|
| 0. Base de testes | Concluída localmente |
| 1. Recálculo das views | Implementada e testada localmente; falta publicar e medir em produção |
| 2 a 5 | Não iniciadas |
| Fora das etapas: abertura do dashboard | Código pronto: a view é lida 2 vezes em vez de 8, e os títulos atrasados têm índice parcial. Com dados fictícios do porte de um grupo grande, de 102 mil para 21 mil blocos por abertura. Nos grupos existentes, o índice precisa ser criado à parte, com `CONCURRENTLY` |

Para rodar também os testes com banco real, defina `TEST_DATABASE_URL`. Cada teste cria e apaga o próprio banco. O `sqlc generate` não grava em pasta cujo caminho contenha `..` (caso de `OneDrive - ..EJFA`): gere em uma cópia e traga o resultado.

## Objetivo

Reduzir o consumo do banco com o mínimo de peças novas e sincronizar automaticamente só das 09:00 às 18:00, em horário global configurável. Sem broker, sem serviço novo: o próprio PostgreSQL continua sendo a fila.

## O que foi constatado

| # | Constatação | Evidência |
|---|---|---|
| 1 | O `REFRESH` das views usava um plano ruim (*nested loop*). | Produção, `grupo_era`: mais de 4 min antes do ajuste, 12,6 s depois. |
| 2 | Os recálculos não têm fila e sobrevivem ao reinício da API. | Produção: 13 rodando e 9 esperando, alguns há mais de 2 h. |
| 3 | Depois de falha ou cancelamento, o `REFRESH` é repetido no modo que bloqueia o dashboard. | `worker.go`, `refreshView` |
| 4 | Basta um módulo falhar para o dashboard não ser atualizado. | `worker.go`, `execute` |
| 5 | Todo sync apaga e regrava todos os movimentos, mesmo sem mudança. | `movimentos_financeiros.go`, `replaceMovimentos` |
| 6 | Os demais módulos gravam linha a linha, uma transação por registro, mesmo sem mudança. | `internal/etl/*.go` |
| 7 | Os índices GIN em `raw` não são usados. | Produção, `grupo_era`: `idx_scan = 0` nos seis. Teste local: regravar sem o GIN de movimentos caiu de 5,4–6,6 s para 2,0–2,2 s. |
| 8 | O incremental busca apenas alterações de "hoje", e o servidor roda em UTC. | `worker.go`, `UltimoSyncAt` |
| 9 | Um único objeto de progresso é compartilhado por todos os syncs; eventos podem ir para a empresa errada. | `main.go` e `reporter.go` (leitura do código, não reproduzido) |
| 10 | "Cancelar job" grava um status que a tabela `sync_jobs` não aceita. | `sync.sql`, `CancelarJob`, e CHECK da migration 000008 |
| 11 | `audit_logs` e o histórico de jobs não têm descarte. | Não há rotina de exclusão no código |
| 12 | A suíte de testes já está falhando. | 6 pacotes Go e 3 testes do frontend, em 15/12/2026 |

## Ponto crítico da janela de horário

Só limitar o horário **causaria perda de dados**. O que fosse alterado na Omie depois das 18:00 não entraria no último sync do dia e, no dia seguinte, ficaria fora do filtro "hoje". Só voltaria no sync completo, 5 a 15 dias depois.

Por isso, a janela e a nova data de corte entram juntas, na mesma etapa. O corte passa a ser: **data do último sync completo em todos os módulos e sem erro, menos 1 dia**, no fuso de São Paulo. Sem sync anterior válido, a busca é completa.

## Etapas

Cada etapa é um commit próprio. Só se passa à seguinte com os testes verdes e a medição conferida em produção.

### Etapa 0: base confiável de testes

- Corrigir os testes que já falham ou registrar o motivo de cada um. Se o teste apontar um erro real, corrigir o código, e não o teste.
- Reunir os testes de integração com PostgreSQL real, usando o schema criado pelo provisioner e `TEST_DATABASE_URL`.

**Aceite:** `go test ./...`, `go vet ./...` e os testes do frontend passam por completo.

### Etapa 1: recálculo das views

- Fila única: um recálculo por vez. Pedidos repetidos do mesmo grupo viram um só.
- Cada recálculo roda em uma transação com `SET LOCAL`: *nested loop* desligado, tempo máximo de 10 min e encerramento se a conexão cair.
- Trava no banco (`pg_advisory_xact_lock`), que vale também para o botão manual e para duas versões da API no ar durante um deploy.
- Modo bloqueante somente se a view nunca foi preenchida.
- Recalcular também quando o sync terminar com falha parcial, se ao menos um módulo concluiu. Distinguir "concluiu" de "mudou dado" depende da etapa 3.
- Preencher a view histórica vazia no próximo sync do grupo, sem esperar o completo.

**Testes:** nunca dois ao mesmo tempo; 5 pedidos do mesmo grupo não geram 5 recálculos; pedido feito durante a execução não se perde; cancelamento não aciona o modo bloqueante; o ajuste não vaza para outras conexões; integração compara o conteúdo da view com e sem o ajuste.

**Aceite:** nenhum recálculo acima de 1 min em produção. Então, desfazer o ajuste provisório: `ALTER DATABASE postgres RESET enable_nestloop;`

### Etapa 2: janela de horário e organização da fila

- Nova tabela `_etl.sync_config`, de linha única: `hora_inicio` (09:00), `hora_fim` (18:00), autor e data da alteração.
- `GET` e `PUT /admin/sync/config`, só para `admin_global`, e dois campos de hora na tela Sync Control.
- Fuso fixo `America/Sao_Paulo`. Às 18:00 nenhum sync automático começa; os que já começaram terminam.
- Nova data de corte do incremental, descrita acima.
- O scheduler só cria jobs quando há vaga, começando pela empresa mais atrasada. As demais continuam vencidas no banco, sem fila em memória que se perca no reinício.
- Se o completo e o incremental vencerem juntos, roda só o completo.
- Um objeto de progresso por job (constatação 9) e correção do cancelamento (constatação 10), interrompendo de fato o sync.

**Testes:** 08:59, 09:00, 17:59 e 18:00; servidor em UTC; início igual ou posterior ao fim é recusado; alteração feita às 20:00 entra no dia seguinte; fim de semana parado; job com erro não avança o corte; nunca mais de N jobs; ordem por atraso; dois jobs simultâneos não trocam eventos; permissão do endpoint.

**Aceite:** um dia completo sem sync automático fora da janela e sem empresa deixada para trás.

### Etapa 3: gravar só o que mudou

- **Movimentos:** comparar uma assinatura do conteúdo recebido com a do último sync. Se igual, não regravar. A assinatura não depende da ordem. O sync completo sempre regrava.
- **Extrato:** mesma comparação, por conta, e gravação em lote (`COPY`).
- **Demais módulos:** gravação em lote por página, em uma transação, atualizando só linhas cujo conteúdo mudou.
- Se nada mudou em nenhum módulo, não recalcular a view, exceto no primeiro sync do dia, porque ela depende da data atual.

**Testes:** dado igual não gera escrita; ordem diferente não conta como mudança; alteração, inclusão e exclusão são detectadas; lançamentos idênticos repetidos são preservados; falha no meio do lote desfaz tudo; uma empresa nunca altera outra; resultado final idêntico ao do método atual.

**Aceite:** segundo sync seguido, sem mudança na Omie, com escrita próxima de zero nas tabelas do grupo.

### Etapa 4: índices e retenção

- Remover os seis índices GIN, após repetir a consulta de uso em todos os grupos.
- Remover `cp_lancamento` e `cr_lancamento`, que repetem o índice da restrição `UNIQUE`.
- Criar `sync_jobs (empresa_id, created_at DESC)`, que a consulta de empresas pressupõe e não existe.
- Descarte diário, em lotes: `audit_logs` com mais de 180 dias e jobs com mais de 90 dias, preservando o último sync válido de cada empresa.

**Testes:** upgrade repetível e sem recriar as views; plano usa o índice novo; descarte respeita prazo e preserva o último sync válido.

**Aceite:** banco sem os índices removidos e telas sem perda de desempenho.

### Etapa 5: medir e decidir

Acompanhar por uma semana e ajustar o limite de syncs e a memória do PostgreSQL com base nos números. Só reescrever a consulta da view se ela ainda pesar.

## O que este plano revoga

| Regra atual | Passa a ser |
|---|---|
| Todo sync regrava os movimentos (commit `b12e920`) | Só regrava se o conteúdo mudou; o download continua completo |
| Dashboard só atualiza se o sync não tiver erro | Atualiza também com falha parcial |
| Incremental filtra por hoje | Filtra desde o último sync válido, menos 1 dia |
| Sync automático 24 h | Apenas na janela configurada |

## Decisões a confirmar

| Decisão | Recomendação |
|---|---|
| Sync manual fora da janela | Permitir |
| Sync completo automático | Também dentro da janela |
| Fins de semana | Rodar, na mesma janela |
| Retenção | 180 dias para auditoria e 90 para jobs; exclusão definitiva |

## Riscos

- **Janela curta:** com 3 syncs por vez, pode não haver tempo para todas as empresas a cada hora. Medir na etapa 2; se faltar, subir para 5 ou usar intervalo de 2 h.
- **Primeiro horário:** às 09:00 todas as empresas estarão vencidas. O limite de vagas evita o pico, mas os dados do início da manhã chegam aos poucos.
- **Deploy:** push em `master` publica automaticamente. Fazer fora do horário de uso.

## Medição antes e depois

Tempo médio dos syncs e maior espera, duração dos recálculos, crescimento de WAL por hora, CPU e memória do container do banco.

## Fora do escopo

Broker de mensagens, serviço separado de workers, particionamento, réplica de leitura e sync por página em paralelo.
