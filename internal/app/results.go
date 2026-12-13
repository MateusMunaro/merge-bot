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
)

type Attempt struct {
	Decision domain.Decision
	Result   Result
	Detail   string
}

type DecisionRecord struct {
	Mode       Mode            `json:"mode"`
	Decision   domain.Decision `json:"decision"`
	Result     Result          `json:"result"`
	Detail     string          `json:"detail,omitempty"`
	RecordedAt time.Time       `json:"recordedAt"`
}
