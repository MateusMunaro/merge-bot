package main

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/makershub/mergebot/internal/domain"
)

// Projection outcomes.
const (
	outMergeNow    = "faria o merge agora"
	outMergeLater  = "entraria depois do pai"
	outConflict    = "merge recusado por conflito"
	outBlocked     = "bloqueado por regra"
	outAfterParent = "bloqueado depois da promoção"
	outWaitParent  = "aguarda o pai"
	outOrphan      = "destino órfão"
	outError       = "erro ao ler"
)

type projection struct {
	Outcome  string   `json:"outcome"`
	Round    int      `json:"round,omitempty"`
	Blockers []string `json:"blockers,omitempty"`
}

// project plays the merge queue forward for the bot with its stack lookup fixed: a retarget
// only follows a parent that is really merged. Round 1 merges what the bot would merge now, in PR
// order (the lease serializes merges per destination). Each merge promotes the children of the
// merged branch; a promoted child is evaluated as if retargeted to the target and, by
// assumption, with a green new gate. Conflicts reported by the diffstat stop a merge.
func (s *simulation) project() {
	type item struct {
		e     *evaluation
		round int
	}
	var queue []item
	for _, e := range s.evals {
		switch {
		case e.failed():
			e.Projection = projection{Outcome: outError}
		case e.PR.DestinationBranch == s.opts.target:
			e.Projection = s.settle(e, e.Decision, 1)
			if e.Projection.Outcome == outMergeNow {
				queue = append(queue, item{e, 1})
			}
		case e.RetargetFrom != nil && !e.wrongRetarget():
			// The parent branch was really merged: the bot promotes this PR right away.
			d := s.promoted(e)
			if p := s.settle(e, d, 2); p.Outcome == outMergeNow {
				e.Projection = projection{Outcome: outMergeLater, Round: 2}
				queue = append(queue, item{e, 2})
			} else {
				e.Projection = projection{Outcome: outAfterParent, Blockers: p.Blockers}
				if p.Outcome == outConflict {
					e.Projection.Outcome = outConflict
				}
			}
		case e.parent == nil:
			e.Projection = projection{Outcome: outOrphan}
		default:
			e.Projection = projection{Outcome: outWaitParent}
		}
	}
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		for _, child := range next.e.children {
			if child.failed() || child.Projection.Outcome != outWaitParent {
				continue
			}
			p := s.settle(child, s.promoted(child), next.round+1)
			switch p.Outcome {
			case outMergeNow:
				child.Projection = projection{Outcome: outMergeLater, Round: next.round + 1}
				queue = append(queue, item{child, next.round + 1})
			case outConflict:
				child.Projection = p
			default:
				child.Projection = projection{Outcome: outAfterParent, Blockers: p.Blockers}
			}
		}
	}
}

// promoted evaluates a stack child as the bot would after retargeting it, assuming the gate
// triggered by the retarget finishes green on the same head.
func (s *simulation) promoted(e *evaluation) domain.Decision {
	snap := e.snapshot
	snap.PullRequest.DestinationBranch = s.opts.target
	snap.Pipeline = &domain.Pipeline{CommitSHA: snap.PullRequest.HeadSHA, Status: domain.PipelineSuccessful}
	return domain.Decide(snap, s.policy)
}

func (s *simulation) settle(e *evaluation, d domain.Decision, round int) projection {
	if d.Action == domain.ActionMerge {
		if len(e.Conflicts) > 0 {
			return projection{Outcome: outConflict, Round: round}
		}
		return projection{Outcome: outMergeNow, Round: round}
	}
	return projection{Outcome: outBlocked, Blockers: blockers(d)}
}

func blockers(d domain.Decision) []string {
	var out []string
	for _, v := range d.Blocking() {
		out = append(out, string(v.Rule)+": "+v.Reason)
	}
	return out
}

func (s *simulation) report() string {
	var b strings.Builder
	o := s.opts
	toTarget, stacked, other := s.partition()
	fmt.Fprintf(&b, "# Simulação do bot de merge: %s/%s\n\n", o.workspace, o.repo)
	fmt.Fprintf(&b, "Gerada em %s com a política `%s` e destino `%s`. ", s.started.Format("02/01/2006 15:04"), s.policy.Version, o.target)
	fmt.Fprintf(&b, "Somente leitura: %d GET pela rede, %d do cache, %d escritas recusadas.\n\n", s.tr.network.Load(), s.tr.hits.Load(), s.tr.refused.Load())
	if o.approvals > 0 {
		fmt.Fprintf(&b, "Aprovação: bastam %d aprovações de quem não é o autor, dadas depois do último push. ", o.approvals)
	} else {
		b.WriteString("Aprovação: todo revisor precisa aprovar depois do último push. ")
	}
	b.WriteString("As decisões vêm do adaptador e das regras do próprio bot. A projeção em cascata supõe que, a cada troca de destino, o novo gate termina verde no mesmo topo e que as aprovações continuam valendo.\n\n")

	b.WriteString("## Resumo\n\n| | PRs |\n|---|---|\n")
	fmt.Fprintf(&b, "| Abertos | %d |\n| Para `%s` | %d |\n| Em pilha (destino é a branch de outro PR aberto) | %d |\n| Outro destino | %d |\n\n",
		len(s.evals), o.target, len(toTarget), len(stacked), len(other))

	b.WriteString("### Decisão agora, PRs para `" + o.target + "`\n\n| Estado | PRs |\n|---|---|\n")
	states := map[string]int{}
	for _, e := range toTarget {
		states[stateLabel(e)]++
	}
	for _, k := range []string{"Faria o merge", "Aguardando", "Retido", "Erro ao ler"} {
		fmt.Fprintf(&b, "| %s | %d |\n", k, states[k])
	}

	b.WriteString("\n### Projeção em cascata, todos os PRs\n\n| Resultado | PRs |\n|---|---|\n")
	outcomes := map[string]int{}
	maxRound := 0
	for _, e := range s.evals {
		outcomes[e.Projection.Outcome]++
		maxRound = max(maxRound, e.Projection.Round)
	}
	for _, k := range []string{outMergeNow, outMergeLater, outConflict, outBlocked, outAfterParent, outWaitParent, outOrphan, outError} {
		if outcomes[k] > 0 {
			fmt.Fprintf(&b, "| %s | %d |\n", k, outcomes[k])
		}
	}
	if maxRound > 1 {
		fmt.Fprintf(&b, "\nA pilha mais longa que avança precisa de %d merges em sequência, cada um com um gate novo do filho promovido.\n", maxRound)
	}

	wrong := 0
	for _, e := range s.evals {
		if e.wrongRetarget() {
			wrong++
		}
	}
	if wrong > 0 {
		fmt.Fprintf(&b, "\n### Como o bot está hoje\n\nNa primeira varredura, o bot trocaria o destino de **%d PRs em pilha para `%s` com o pai ainda aberto** (no modo sombra, comentaria nesses PRs que o pai já entrou). A projeção acima supõe essa consulta corrigida; veja o primeiro achado.\n", wrong, o.target)
	}

	s.writeFindings(&b)
	s.writeBlockers(&b, toTarget)
	s.writeStacks(&b)
	s.writeTable(&b, "PRs para `"+o.target+"`", toTarget, false)
	s.writeTable(&b, "PRs em pilha e com outro destino", append(stacked, other...), true)
	return b.String()
}

func (s *simulation) partition() (toTarget, stacked, other []*evaluation) {
	for _, e := range s.evals {
		switch {
		case e.PR.DestinationBranch == s.opts.target:
			toTarget = append(toTarget, e)
		case e.parent != nil:
			stacked = append(stacked, e)
		default:
			other = append(other, e)
		}
	}
	return
}

func stateLabel(e *evaluation) string {
	if e.failed() {
		return "Erro ao ler"
	}
	switch e.Decision.State {
	case domain.StateReady:
		return "Faria o merge"
	case domain.StateHeld:
		return "Retido"
	case domain.StateIgnored:
		return "Ignorado"
	default:
		return "Aguardando"
	}
}

func (s *simulation) writeFindings(b *strings.Builder) {
	b.WriteString("\n## Achados sobre o bot\n\n")
	var drafts, hiddenGreen, hiddenOther, noPipeline, badRetarget, reusedBranch, parentMerged, conflicts, orphans, errs []string
	totalDrafts, draftsToTarget, unseenDrafts := 0, 0, 0
	for _, e := range s.evals {
		id := fmt.Sprintf("#%d", e.PR.ID)
		if e.failed() {
			errs = append(errs, id+": "+truncate(e.Error, 160))
			continue
		}
		if e.Info.Draft {
			totalDrafts++
			if e.PR.DestinationBranch == s.opts.target {
				draftsToTarget++
			}
			if !e.PR.Draft {
				unseenDrafts++
			}
			if e.Decision.Action == domain.ActionMerge || e.Projection.Outcome == outMergeLater {
				drafts = append(drafts, id)
			}
		}
		if g := e.Gate; g != nil {
			switch {
			case g.Pipeline && g.Status == "SUCCESSFUL" && g.WouldMerge:
				hiddenGreen = append(hiddenGreen, fmt.Sprintf("%s (verde em %s): **faria o merge** se o adaptador visse esse gate", id, g.Created))
			case g.Pipeline && g.Status == "SUCCESSFUL":
				hiddenGreen = append(hiddenGreen, fmt.Sprintf("%s (verde em %s): outras regras ainda seguram", id, g.Created))
			case g.Pipeline:
				hiddenOther = append(hiddenOther, fmt.Sprintf("%s (%s em %s)", id, strings.ToLower(g.Status), g.Created))
			default:
				noPipeline = append(noPipeline, id)
			}
		}
		switch {
		case e.wrongRetarget():
			badRetarget = append(badRetarget, fmt.Sprintf("%s → `%s`: a consulta devolveu o PR #%d, que está %s",
				id, e.PR.DestinationBranch, e.RetargetFrom.ID, e.RetargetFrom.State))
		case e.RetargetFrom != nil && e.parent != nil && e.parent.PR.ID == e.RetargetFrom.ID:
			parentMerged = append(parentMerged, fmt.Sprintf("%s: o pai #%d entrou em `%s`; o bot trocaria o destino do filho para lá",
				id, e.RetargetFrom.ID, e.RetargetFrom.DestinationBranch))
		case e.RetargetFrom != nil && e.parent != nil:
			reusedBranch = append(reusedBranch, fmt.Sprintf("%s: o pai #%d (`%s`) está aberto, mas a branch já teve o PR #%d mergeado",
				id, e.parent.PR.ID, e.PR.DestinationBranch, e.RetargetFrom.ID))
		}
		if len(e.Conflicts) > 0 {
			conflicts = append(conflicts, fmt.Sprintf("%s (%s)", id, truncate(strings.Join(e.Conflicts, ", "), 120)))
		}
		if e.Projection.Outcome == outOrphan {
			orphans = append(orphans, fmt.Sprintf("%s → `%s`", id, e.PR.DestinationBranch))
		}
	}
	finding := func(title, detail string, items []string) {
		if len(items) == 0 {
			return
		}
		fmt.Fprintf(b, "**%s (%d).** %s\n\n", title, len(items), detail)
		for _, it := range items {
			b.WriteString("- " + it + "\n")
		}
		b.WriteString("\n")
	}
	finding("Troca de destino indevida", "A cura de pilha acharia como pai mergeado um PR que não está mergeado e trocaria o destino do filho com o pai ainda aberto. Lembre que o Bitbucket ignora o parâmetro `state` quando a consulta tem `q`.", badRetarget)
	finding("Branch do pai reaproveitada", "A branch de destino é fonte de um PR aberto e também de um PR já mergeado. A cura de pilha trocaria o destino antes do pai atual entrar.", reusedBranch)
	finding("Pai que entrou durante a leitura", "O pai estava aberto na lista de PRs (que pode ter vindo do cache) e já tinha entrado quando a consulta do pai rodou. A promoção está certa: o filho vai para onde o pai entrou.", parentMerged)
	switch {
	case unseenDrafts > 0:
		fmt.Fprintf(b, "**Rascunhos invisíveis para o bot (%d).** %d dos %d PRs abertos são rascunho no Bitbucket (%d para `%s`), mas o adaptador lê %d deles como prontos. A parte de `R-OPEN-TO-TARGET` que espera rascunhos não dispara para eles, e `Children` os promove.\n\n",
			unseenDrafts, totalDrafts, len(s.evals), draftsToTarget, s.opts.target, unseenDrafts)
	case totalDrafts > 0:
		fmt.Fprintf(b, "**Rascunhos.** %d dos %d PRs abertos são rascunho (%d para `%s`). O adaptador lê o campo `draft`: o bot não os mergeia nem os promove na pilha, e não apaga a branch de um pai enquanto um rascunho apontar para ela.\n\n",
			totalDrafts, len(s.evals), draftsToTarget, s.opts.target)
	}
	finding("Rascunho que o bot mergearia", "Rascunhos que o bot mergearia agora ou na projeção, porque não sabe que são rascunho.", drafts)
	finding("Gate verde que o adaptador não vê", "Existe pipeline verde no topo, mas o adaptador não o encontrou. O bot espera um gate que já passou.", hiddenGreen)
	finding("Gate no topo que o adaptador não vê, não verde", "Existe pipeline no topo que o adaptador não encontrou; o bot também esperaria, mas pelo motivo errado.", hiddenOther)
	finding("Sem pipeline no topo", "Nenhum pipeline rodou no commit atual. O bot espera corretamente; nada dispara o gate sozinho fora de uma promoção.", noPipeline)
	finding("Conflito com o destino", "O diffstat do Bitbucket marca conflito. O bot só descobre ao tentar o merge, registra a falha e espera um push.", conflicts)
	finding("Destino órfão", "O destino não é o alvo, não é branch de PR aberto e nunca teve PR mergeado. O bot ignora o PR para sempre.", orphans)
	finding("Erro ao montar o retrato", "O bot não conseguiria avaliar estes PRs e tentaria de novo com backoff.", errs)
}

func (s *simulation) writeBlockers(b *strings.Builder, toTarget []*evaluation) {
	fmt.Fprintf(b, "## O que segura os PRs para `%s`\n\nUm PR pode ter mais de um bloqueio.\n\n| Regra | PRs | Exemplos |\n|---|---|---|\n", s.opts.target)
	count := map[domain.RuleID][]string{}
	for _, e := range toTarget {
		if e.failed() {
			continue
		}
		for _, v := range e.Decision.Blocking() {
			count[v.Rule] = append(count[v.Rule], fmt.Sprintf("#%d", e.PR.ID))
		}
	}
	ids := make([]domain.RuleID, 0, len(count))
	for id := range count {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return len(count[ids[i]]) > len(count[ids[j]]) })
	for _, id := range ids {
		prs := count[id]
		fmt.Fprintf(b, "| `%s` | %d | %s |\n", id, len(prs), truncate(strings.Join(prs, " "), 90))
	}
	b.WriteString("\n")
}

func (s *simulation) writeStacks(b *strings.Builder) {
	type stack struct {
		root        *evaluation
		size, depth int
		merged      int
	}
	var stacks []stack
	for _, e := range s.evals {
		if e.parent != nil || len(e.children) == 0 {
			continue
		}
		st := stack{root: e}
		seen := map[*evaluation]bool{}
		var walk func(n *evaluation, depth int)
		walk = func(n *evaluation, depth int) {
			if seen[n] {
				return
			}
			seen[n] = true
			st.size++
			st.depth = max(st.depth, depth)
			if o := n.Projection.Outcome; o == outMergeNow || o == outMergeLater {
				st.merged++
			}
			for _, c := range n.children {
				walk(c, depth+1)
			}
		}
		walk(e, 0)
		stacks = append(stacks, st)
	}
	if len(stacks) == 0 {
		return
	}
	sort.Slice(stacks, func(i, j int) bool { return stacks[i].size > stacks[j].size })
	b.WriteString("## Pilhas\n\n| Base | Destino da base | PRs | Profundidade | Entrariam na projeção |\n|---|---|---|---|---|\n")
	for _, st := range stacks {
		fmt.Fprintf(b, "| #%d %s | `%s` | %d | %d | %d |\n", st.root.PR.ID, truncate(title(st.root), 60),
			st.root.PR.DestinationBranch, st.size, st.depth, st.merged)
	}
	b.WriteString("\n")
}

func (s *simulation) writeTable(b *strings.Builder, heading string, list []*evaluation, stacked bool) {
	if len(list) == 0 {
		return
	}
	fmt.Fprintf(b, "## %s\n\n", heading)
	if stacked {
		b.WriteString("| PR | Título | Autor | Destino | Projeção | Bloqueios |\n|---|---|---|---|---|---|\n")
	} else {
		b.WriteString("| PR | Título | Autor | Atualizado | Decisão | Projeção | Bloqueios |\n|---|---|---|---|---|---|---|\n")
	}
	for _, e := range list {
		link := fmt.Sprintf("#%d", e.PR.ID)
		if e.Info.Links.HTML.Href != "" {
			link = fmt.Sprintf("[#%d](%s)", e.PR.ID, e.Info.Links.HTML.Href)
		}
		block := e.Projection.Blockers
		if !stacked && len(block) == 0 {
			block = blockers(e.Decision)
		}
		if e.failed() {
			block = []string{truncate(e.Error, 120)}
		}
		proj := e.Projection.Outcome
		if e.Projection.Round > 0 {
			proj += fmt.Sprintf(" (rodada %d)", e.Projection.Round)
		}
		if e.Info.Draft {
			proj += ", rascunho"
		}
		cells := []string{link, cell(truncate(title(e), 70)), cell(e.Info.Author.Name)}
		if stacked {
			dest := "`" + e.PR.DestinationBranch + "`"
			if e.parent != nil {
				dest = fmt.Sprintf("#%d", e.parent.PR.ID)
			}
			cells = append(cells, dest)
		} else {
			cells = append(cells, date(e.Info.Updated), stateLabel(e))
		}
		cells = append(cells, proj, cell(strings.Join(shortBlockers(block), "; ")))
		b.WriteString("| " + strings.Join(cells, " | ") + " |\n")
	}
	b.WriteString("\n")
}

func shortBlockers(list []string) []string {
	out := make([]string, 0, len(list))
	for _, item := range list {
		out = append(out, truncate(strings.TrimPrefix(item, "R-"), 110))
	}
	return out
}

func title(e *evaluation) string {
	if e.Info.Title != "" {
		return e.Info.Title
	}
	return e.PR.Title
}

func date(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("02/01/2006")
}

func cell(s string) string {
	return strings.NewReplacer("|", "\\|", "\n", " ").Replace(s)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
