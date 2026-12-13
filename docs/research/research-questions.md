# Questões de pesquisa centrais

Registradas em 06/12/2026. O projeto segue Design Science Research: o bot de merge é o artefato, e a avaliação final é um estudo de caso no repositório real.

| ID | Questão | Como se mede | Fase |
|---|---|---|---|
| RQ1 | O bot decide igual a quem integra hoje? | Matriz de confusão do modo sombra: decisão do bot × ação humana, por PR. Meta de falso positivo: zero. | Modo sombra |
| RQ2 | Que tipos de falha de integração escapam do gate por PR, e com que frequência? | Classificação de cada falha pela taxonomia de conflitos (textual, build, teste, semântico), registrada no `decision_log`. | Modo sombra e merge ligado |
| RQ3 | Em pilhas, a troca de destino com merge commit preserva a validade das aprovações e do gate? Em que casos não preserva? | Cenários de pilha (linear e em árvore), mudança de merge base após o retarget, resultado do gate antes e depois da troca. | Regra de pilha |
| RQ4 (futura) | Que qualidade tem a resolução feita pelo agente, medida com os critérios de avaliação de ferramentas de merge? | Critérios de avaliação de ferramentas de merge, a alinhar com os trabalhos anteriores do pesquisador. | Agente |

## Consequências para o projeto

- O `decision_log` e os eventos do outbox registram, desde a v1, o tipo de cada falha de integração (insumo da RQ2).
- Os modos `Shadow`/`Live`/`Off` do executor existem para viabilizar a RQ1.
- A taxonomia e as métricas ainda serão alinhadas com os trabalhos publicados do pesquisador.
