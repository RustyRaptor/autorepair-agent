// Package core holds the pure decisions of the repair loop: the phase machine,
// budgets and incident sessions. It has no clock, network or file access.
package core

import "time"

// Phase is the escalation stage of one incident.
type Phase int

const (
	// PhaseDetect watches the target and opens an incident on failure.
	PhaseDetect Phase = iota
	// PhaseRecover applies deterministic remedies: updates, restart, cache.
	PhaseRecover
	// PhaseSearchDeterministic matches the error against issues and PRs.
	PhaseSearchDeterministic
	// PhaseSearchLLM lets a model pick a PR through restricted tools.
	PhaseSearchLLM
	// PhasePatchLLM lets a model author, test and promote a patch.
	PhasePatchLLM
)

func (p Phase) String() string {
	switch p {
	case PhaseDetect:
		return "detect"
	case PhaseRecover:
		return "recover"
	case PhaseSearchDeterministic:
		return "search-deterministic"
	case PhaseSearchLLM:
		return "search-llm"
	case PhasePatchLLM:
		return "patch-llm"
	default:
		return "unknown"
	}
}

// Budgets are the per-phase attempt ceilings and intervals. Configuration, not
// code: a target may need a slower loop.
type Budgets struct {
	DetectEvery       time.Duration
	RecoverEvery      time.Duration
	SearchEvery       time.Duration
	LLMSearchEvery    time.Duration
	RecoverAttempts   int
	SearchAttempts    int
	LLMSearchAttempts int
	PatchAttempts     int
}

// DefaultBudgets are the values from requirements rev 2.
func DefaultBudgets() Budgets {
	return Budgets{
		DetectEvery:       2 * time.Hour,
		RecoverEvery:      5 * time.Hour,
		SearchEvery:       5 * time.Hour,
		LLMSearchEvery:    10 * time.Minute,
		RecoverAttempts:   3,
		SearchAttempts:    3,
		LLMSearchAttempts: 2,
		PatchAttempts:     5,
	}
}

// Attempts is the ceiling for a phase.
func (b Budgets) Attempts(p Phase) int {
	switch p {
	case PhaseDetect:
		return 1
	case PhaseRecover:
		return b.RecoverAttempts
	case PhaseSearchDeterministic:
		return b.SearchAttempts
	case PhaseSearchLLM:
		return b.LLMSearchAttempts
	case PhasePatchLLM:
		return b.PatchAttempts
	default:
		return 1
	}
}

// Interval is how long to wait before retrying inside a phase.
func (b Budgets) Interval(p Phase) time.Duration {
	switch p {
	case PhaseDetect:
		return b.DetectEvery
	case PhaseRecover:
		return b.RecoverEvery
	case PhaseSearchDeterministic:
		return b.SearchEvery
	case PhaseSearchLLM:
		return b.LLMSearchEvery
	case PhasePatchLLM:
		return 0
	default:
		return b.DetectEvery
	}
}

// Session is the durable state of the loop: which phase, how many attempts are
// spent there, and when the next one is due.
type Session struct {
	Version             int       `json:"version"`
	Phase               Phase     `json:"phase"`
	Attempts            int       `json:"attempts"`
	NextDue             time.Time `json:"next_due"`
	Incident            string    `json:"incident,omitempty"`
	Status              string    `json:"status,omitempty"`
	ConsecutiveFailures int       `json:"consecutive_failures,omitempty"`
	// LastProductionError carries a rolled-back patch's failure into the next
	// phase-4 attempt.
	LastProductionError string `json:"last_production_error,omitempty"`
}

// SessionVersion is bumped when a field changes meaning.
const SessionVersion = 1

// Due reports whether the loop may act at now.
func (s Session) Due(now time.Time) bool { return !now.Before(s.NextDue) }
