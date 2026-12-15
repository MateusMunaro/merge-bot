package app

import (
	"errors"
	"fmt"
	"time"

	"github.com/makershub/mergebot/internal/domain"
)

var ErrRetryLater = errors.New("tentar de novo mais tarde")

type Mode string

const (
	ModeLive   Mode = "live"
	ModeShadow Mode = "shadow"
	ModeOff    Mode = "off"
)

func ParseMode(raw string) (Mode, error) {
	switch m := Mode(raw); m {
	case ModeLive, ModeShadow, ModeOff:
		return m, nil
	default:
		return "", fmt.Errorf("modo desconhecido %q: use live, shadow ou off", raw)
	}
}

type Result string

const (
	ResultEvaluated    Result = "EVALUATED"
	ResultQueued       Result = "QUEUED"
	ResultStale        Result = "STALE"
	ResultMerged       Result = "MERGED"
	ResultMergePending Result = "MERGE_PENDING"
	ResultConflict     Result = "CONFLICT"
	ResultRejected     Result = "REJECTED"
	ResultSimulated    Result = "SIMULATED"
	ResultRetargeted   Result = "RETARGETED"
	ResultAbandoned    Result = "ABANDONED"
	// ResultAwaitingRunner: o pai já entrou, mas não há vaga nas máquinas para o gate do filho.
	ResultAwaitingRunner Result = "AWAITING_RUNNER"
	// ResultGateStarted: a plataforma não iniciou o gate depois da troca de destino, e o bot iniciou.
	ResultGateStarted Result = "GATE_STARTED"
)

// promotesStack diz se o resultado fala da subida do PR na pilha, e não das regras de merge.
func (r Result) promotesStack() bool {
	return r == ResultRetargeted || r == ResultAwaitingRunner
}

type Attempt struct {
	Decision domain.Decision
	Result   Result
	Detail   string
	// Base é o novo destino de um PR da pilha (ResultRetargeted e ResultAwaitingRunner).
	Base string
}

type DecisionRecord struct {
	Mode       Mode            `json:"mode"`
	Decision   domain.Decision `json:"decision"`
	Result     Result          `json:"result"`
	Detail     string          `json:"detail,omitempty"`
	Base       string          `json:"base,omitempty"`
	RecordedAt time.Time       `json:"recordedAt"`
}
