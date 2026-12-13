# GitHub no Render e no Neon

Use o `Dockerfile` do projeto em um **Web Service** no Render. O alvo padrão é `mergebot`. Crie um banco PostgreSQL no Neon para o piloto e use a URL de conexão direta com TLS em `DATABASE_URL`. O bot aplica as migrations na inicialização.

Cada serviço acompanha um repositório. Para testar outro repositório, use um banco dedicado e uma URL de webhook própria. Se quiser rodar os pilotos em paralelo, use uma GitHub App por URL de webhook.

## Criar a GitHub App

1. Crie uma GitHub App e instale-a apenas no repositório do piloto. Copie o **App ID** e o **Installation ID**, que aparece no final da URL da instalação.
2. Gere uma chave privada na página da App e guarde o conteúdo completo do arquivo PEM como segredo no Render.
3. Configure a URL do webhook como `https://SEU-SERVICO.onrender.com/webhooks/github`, mantenha a verificação TLS e use o mesmo segredo nos dois lados.
4. Habilite **Pull requests: Read & write**, **Checks: Read-only**, **Actions: Read-only** e **Contents: Read-only**. A escrita em pull requests permite publicar o comentário de decisão em `shadow`. Se ativar `live`, conceda também escrita em **Contents** e confirme que o repositório permite o método de merge escolhido.
5. Assine **Pull request**, **Pull request review**, **Pull request review comment**, **Pull request review thread** e **Check run**. O bot também faz uma varredura dos PRs abertos na inicialização e periodicamente enquanto o processo está ativo.

## Variáveis do Render

| Variável | Valor para o piloto |
| --- | --- |
| `MERGEBOT_PROVIDER` | `github` |
| `MERGEBOT_MODE` | `shadow` para comentar o que faria, `off` para registrar só no banco |
| `HTTP_ADDR` | `:10000` |
| `DATABASE_URL` | URL direta do banco Neon com `sslmode=require` |
| `WEBHOOK_SECRET` | Mesmo segredo da GitHub App |
| `GITHUB_REPOSITORY` | `owner/repo` |
| `GITHUB_APP_ID` | App ID numérico |
| `GITHUB_INSTALLATION_ID` | Installation ID numérico |
| `GITHUB_PRIVATE_KEY` | PEM completo, com quebras de linha |
| `GITHUB_REQUIRED_CHECKS` | Nomes exatos dos check runs, separados por vírgulas, por exemplo `build,test` |
| `TARGET_BRANCH` | `dev` por padrão. Use `main` se for o destino do piloto |
| `GITHUB_CHECK_APP` | Slug da App que publica os checks. Padrão `github-actions` |
| `GITHUB_MERGE_METHOD` | `merge` por padrão. Também aceita `squash` ou `rebase` |

Use `/healthz` como Health Check Path no Render. Para verificar o banco após o deploy, abra `/readyz` e confirme HTTP 200. O token de instalação é gerado e renovado pelo bot.

## Validar o piloto

1. Abra um PR para a branch configurada com uma mudança fora dos caminhos sensíveis. Por padrão, isso inclui manter `.github/workflows/**` e `.github/actions/**` fora do PR de teste.
2. Peça aprovação a um revisor humano independente com acesso de colaboração ou uma solicitação de revisão no PR. A aprovação precisa ser para o commit atual. Resolva as conversas de revisão abertas.
3. Aguarde o sucesso de todos os checks configurados. Use o nome do *check run*, que pode ser diferente do nome do arquivo YAML ou do workflow. Em `shadow`, procure o comentário dizendo que o bot faria o merge e o resultado `SIMULATED` na tabela `decision_log`.
4. Envie outro commit e confirme que o bot volta a aguardar aprovação para o novo topo. Rode também um cenário com check vermelho.

Para testar pilhas em `live`, mantenha as branches da pilha no mesmo repositório e inclua `edited` nos eventos do workflow de CI, além de `opened`, `synchronize` e `reopened`. Após trocar a base, o bot exige checks de um workflow do GitHub Actions criado depois da troca para o PR, o destino e o topo atuais. Se outro provedor publica os checks, PRs que mudaram de base aguardam revisão manual. Mantenha os checks e aprovações exigidos também nas regras da branch e deixe a App sujeita a essas regras.

No plano gratuito do Render, abra `/readyz` para acordar o serviço antes do primeiro teste. Se uma entrega tiver expirado enquanto o serviço iniciava, reenvie-a em **Advanced → Recent Deliveries** na GitHub App.

Documentação oficial de [autenticação da GitHub App](https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/authenticating-as-a-github-app-installation), [webhooks](https://docs.github.com/en/webhooks/webhook-events-and-payloads) e [eventos do GitHub Actions](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#pull_request).
