# Catálogo de regras

Política em vigor: `2026.12.15-1` (`internal/domain/rules/policy.go`).

Nenhuma regra entra no código sem ficha aqui. Todas começam como **hipótese**: passam a **validada** quando o estudo de caso (RQ1) mostrar que a regra concorda com quem integra hoje, sem falso positivo.

| ID | Enunciado testável | Resultado quando falha | Origem | Status | Evidência |
|---|---|---|---|---|---|
| `R-OPEN-TO-TARGET` | O PR está aberto e o destino é a branch alvo (`dev`) | Ignorar | Plano, 01/12 | hipótese | `rules_test.go`, cenário 06 (PR C) |
| `R-NO-SENSITIVE-PATHS` | O diffstat não toca `bitbucket-pipelines.yml`, `scripts/ci/**`, `tools/*guard*`, `.husky/**` | Reter | Plano, 01/12 (o YAML que roda é o da branch do PR) | hipótese | `rules_test.go`, propriedade S4, cenário 02 |
| `R-GATE-GREEN-ON-HEAD` | O pipeline de PR mais recente no topo atual e contra o destino atual terminou verde. Pipeline custom rodado à mão na branch não conta | Aguardar | ADR 0155; destino e custom em 15/12 | hipótese | `rules_test.go`, propriedade S1, cenários 04 e 10, `flow_test.go` |
| `R-INDEPENDENT-REVIEWER` | Há ao menos um revisor que não é o autor | Aguardar | ADR 0155 | hipótese | `rules_test.go`, cenário 09 |
| `R-APPROVAL-AFTER-PUSH` | Com `MIN_APPROVALS=0`, todo revisor aprovou; com `MIN_APPROVALS=N`, ao menos N pessoas além do autor aprovaram. Só conta aprovação em `/activity` posterior ao primeiro aparecimento do topo atual. Com N, a versão da política ganha o sufixo `+min-approvals=N` | Aguardar | ADR 0155; N=3 pedido em 15/12 para o makershub | hipótese | `rules_test.go`, cenário 03 |
| `R-NO-CHANGES-REQUESTED` | Nenhum participante está com "mudança pedida" | Aguardar | Plano, 01/12 | hipótese | `rules_test.go` |
| `R-NO-OPEN-TASKS` | Nenhuma task aberta | Aguardar | Plano, 01/12 | hipótese | `rules_test.go` |
| `R-NO-FAILED-MERGE-ON-HEAD` | O último merge tentado neste topo não falhou | Aguardar | Plano, 01/12 ("volta a Aguardando no próximo push"); achado da bancada em 06/12 | hipótese | `rules_test.go`, cenário 07 |
| `R-NO-OPEN-DEPENDENCY` | O PR não leva junto o topo de outro PR aberto. Conferida só logo antes do merge, com a trava da branch | Aguardar | Pedido de 15/12: nunca inverter a ordem dos PRs | hipótese | `stack_test.go`, `flow_test.go` |
| `R-POLICY-NOT-EMPTY` | A política tem regras | Reter | Salvaguarda de projeto | hipótese | `TestEmptyPolicyHolds` |

## Invariantes

| ID | Propriedade | Verificação |
|---|---|---|
| S1 | Nunca entra merge sem gate verde no SHA mergeado | Teste de propriedade (`invariants_test.go`) e checagem em todo cenário da bancada |
| S2 | No máximo um merge em andamento por branch de destino | Lease com fencing token no Postgres. **Sem teste concorrente ainda** |
| S3 | Toda escrita tem uma decisão registrada | `decision_log` + outbox na mesma transação. **Sem teste contra Postgres ainda** |
| S4 | PR com caminho sensível nunca é mergeado | Teste de propriedade e checagem em todo cenário |
| S5 | Um PR nunca entra antes de um PR aberto cujo topo ele carrega | 300 pilhas sorteadas (`TestRandomForestsKeepOrderAndLoad`) |
| S6 | Promover um filho custa um pipeline, e o bot não inicia gate com `MAX_ACTIVE_PIPELINES` ou mais ativos | O mesmo sorteio e `valve_test.go` |
| L1 | PR pronto entra sem intervenção | Cenários 01, 05, 08, 11, 12 |

## Ameaça conhecida a S1

A API de merge do Bitbucket não aceita o SHA como condição. Entre a releitura do executor e o merge existe uma janela em que um push pode entrar. Mitigação pendente: conferir, depois do merge, se o pai do merge commit é o topo verificado, e registrar violação se não for.

## A verificar na API real

- Se a troca de destino feita pela API também inicia o pipeline. No makershub ele começou em todas as trocas observadas, mas nenhuma foi feita pelo bot. Se não iniciar em 3 minutos, o bot inicia um.
- Se `POST /pipelines/` com `pipeline_pullrequest_target` dispara o gate do PR. O bot só usa isso quando a plataforma não iniciou o gate.
- Se o merge com conflito responde 409 ou 400 (o adaptador trata os dois).
- Se o PR mergeado com `close_source_branch: false` ainda informa que o autor pediu para fechar a branch. Se não informar, a branch de um pai com filhos sobra.

Confirmado em dez/2026: o Bitbucket troca o destino dos filhos quando a branch do pai é apagada no merge. Por isso o bot mergeia sem fechar a branch, e só a apaga depois que o último filho saiu dela.
