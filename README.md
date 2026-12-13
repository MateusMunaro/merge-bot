# Bot de merge da dev

Serviço que recebe os avisos do Bitbucket, relê o PR na API, decide de forma determinística se ele pode entrar na `dev` e, se puder, faz o merge. Quando o PR é base de uma pilha, promove os filhos.

O projeto segue Design Science Research. As questões de pesquisa estão em `docs/research/research-questions.md` e as regras, cada uma com ficha, em `docs/rules/catalog.md`.

Para testar com uma GitHub App, veja [GitHub no Render e no Neon](docs/github.md).

## Rodar localmente

```sh
docker compose up --build
```

Sobe três serviços:

| Serviço | Porta | Papel |
|---|---|---|
| `postgres` | 5432 | Trava por branch, avisos já vistos, merges pendentes, `decision_log` e outbox |
| `fakebitbucket` | 9090 | Bitbucket falso em memória, que envia webhooks assinados para o bot |
| `mergebot` | 8080 | O bot, em modo `live` contra o Bitbucket falso |

Para rodar em modo sombra: `MERGEBOT_MODE=shadow docker compose up --build`.

## Rodar um cenário

```sh
scripts/scenario.sh 05-pilha-linear
```

O script carrega o cenário no Bitbucket falso, dispara um aviso e imprime o estado final: merges, trocas de destino, gates disparados e comentários.

As decisões ficam no banco:

```sh
docker compose exec postgres psql -U mergebot -c \
  "SELECT pr_id, state, result, detail, recorded_at FROM decision_log ORDER BY id"
```

## Testes

```sh
go test ./...
```

- `internal/domain/rules`: uma tabela de casos por regra e testes de propriedade para os invariantes S1 e S4, além do determinismo da decisão.
- `test/casestudy`: a bancada. Roda os 12 cenários de `scenarios/` contra o Bitbucket falso nos modos `live`, `shadow` e `off`, e checa S1 e S4 em todo merge.

## Arquitetura

```
cmd/mergebot          composição e ciclo de vida
cmd/fakebitbucket     Bitbucket falso para a bancada
internal/domain       Decide(snapshot, política) -> decisão, sem I/O
internal/domain/rules uma regra por arquivo
internal/app          reconciliador, executor, pilha, varredura, outbox, relatório
internal/adapters     bitbucket, postgres, webhook, memory, eventlog
internal/workqueue    fila com deduplicação por chave e backoff
```

O webhook é só um aviso. A cada aviso, e a cada varredura, o reconciliador relê o PR e recalcula tudo, então aviso perdido, repetido ou fora de ordem não muda o resultado. Só o executor escreve, segurando a trava da branch de destino e relendo o PR antes do merge.

## Configuração

| Variável | Padrão | |
|---|---|---|
| `MERGEBOT_MODE` | `shadow` | `live`, `shadow` (comenta o que faria) ou `off` (só registra) |
| `TARGET_BRANCH` | `dev` | |
| `DATABASE_URL` | obrigatória | |
| `WEBHOOK_SECRET` | obrigatória | segredo HMAC do webhook |
| `BITBUCKET_BASE_URL` | `https://api.bitbucket.org/2.0` | |
| `BITBUCKET_WORKSPACE`, `BITBUCKET_REPOSITORY`, `BITBUCKET_TOKEN` | obrigatórias | |
| `BITBUCKET_GATE_SELECTOR` | vazio | seletor custom para disparar o gate |
| `SENSITIVE_PATHS` | ver catálogo | lista separada por vírgula |
| `WORKERS` | `4` | |
| `SWEEP_INTERVAL` | `5m` | |
| `LEASE_TTL` | `10m` | |
| `PENDING_TIMEOUT` | `15m` | espera por merge que respondeu 202 |
