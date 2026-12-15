package app

import (
	"fmt"
	"strings"

	"github.com/makershub/mergebot/internal/domain"
)

type CommentRenderer interface {
	Render(record DecisionRecord) string
}

type MarkdownRenderer struct {
	TargetBranch string
}

func (m MarkdownRenderer) Render(record DecisionRecord) string {
	var b strings.Builder
	b.WriteString("### Bot de merge\n\n")
	fmt.Fprintf(&b, "Modo `%s` · política `%s` · topo `%s`\n\n",
		record.Mode, record.Decision.PolicyVersion, record.Decision.PullRequest.HeadSHA.Short())
	fmt.Fprintf(&b, "**%s**\n", m.headline(record))
	for _, v := range record.Decision.Blocking() {
		if record.Result.promotesStack() {
			break
		}
		fmt.Fprintf(&b, "\n- `%s` %s", v.Rule, v.Reason)
	}
	return b.String()
}

func (m MarkdownRenderer) headline(record DecisionRecord) string {
	if text, ok := m.resultHeadline(record); ok {
		return text
	}
	return stateHeadline(record.Decision.State)
}

func (m MarkdownRenderer) resultHeadline(record DecisionRecord) (string, bool) {
	simulated := record.Mode != ModeLive
	switch record.Result {
	case ResultMerged:
		return fmt.Sprintf("Merge feito na `%s`.", m.TargetBranch), true
	case ResultSimulated:
		return fmt.Sprintf("Eu faria o merge deste PR na `%s` agora (modo %s).", m.TargetBranch, record.Mode), true
	case ResultMergePending:
		return "Merge enviado. Aguardando confirmação da plataforma.", true
	case ResultConflict:
		return fmt.Sprintf("O merge foi recusado por conflito com a `%s`. Atualize a branch: o bot não resolve conflitos.", m.TargetBranch), true
	case ResultRejected:
		return "A plataforma recusou o merge: " + record.Detail, true
	case ResultAbandoned:
		return "O merge não foi confirmado. O bot vai reavaliar o PR.", true
	case ResultQueued:
		return fmt.Sprintf("Pronto. Aguardando a vez na fila da `%s`.", m.TargetBranch), true
	case ResultRetargeted:
		base := record.Base
		if base == "" {
			base = m.TargetBranch
		}
		if simulated {
			return fmt.Sprintf("O PR pai (`%s`) já entrou. Eu trocaria o destino para `%s` e aguardaria um novo gate.", record.Detail, base), true
		}
		return fmt.Sprintf("O PR pai (`%s`) já entrou. Destino trocado para `%s`. Aguardando um novo gate.", record.Detail, base), true
	case ResultAwaitingRunner:
		return fmt.Sprintf("O PR pai (`%s`) já entrou. Este PR passa a apontar para `%s` assim que houver vaga nas máquinas de teste.", record.Detail, record.Base), true
	case ResultGateStarted:
		return fmt.Sprintf("A plataforma não iniciou o gate contra `%s` depois da troca de destino. Iniciei um.", record.Decision.PullRequest.DestinationBranch), true
	default:
		return "", false
	}
}

func stateHeadline(state domain.State) string {
	switch state {
	case domain.StateReady:
		return "Pronto para o merge."
	case domain.StateHeld:
		return "Retido: o merge deste PR fica com uma pessoa com permissão."
	case domain.StateIgnored:
		return "Fora do escopo do bot."
	default:
		return "Aguardando:"
	}
}
