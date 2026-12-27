package core

import (
	"errors"
	"fmt"
	"time"
)

// EventKind is what happened since the last decision.
type EventKind int

const (
	// EvProbePassed the target is healthy.
	EvProbePassed EventKind = iota
	// EvProbeFailed the target failed a real health probe.
	EvProbeFailed
	// EvAttemptSucceeded the phase's action fixed the target.
	EvAttemptSucceeded
	// EvAttemptFailed the phase's action did not fix the target.
	EvAttemptFailed
	// EvRolledBack a promoted patch failed in production and was rolled back.
	EvRolledBack
)

func (k EventKind) String() string {
	switch k {
	case EvProbePassed:
		return "probe-passed"
	case EvProbeFailed:
		return "probe-failed"
	case EvAttemptSucceeded:
		return "attempt-succeeded"
	case EvAttemptFailed:
		return "attempt-failed"
	case EvRolledBack:
		return "rolled-back"
	default:
		return "unknown"
	}
}

// Event is one fact the shell observed, with no decisions in it.
type Event struct {
	Kind       EventKind
	Incident   string
	Class      string
	Production string
}

// ActionKind is the one thing the shell should do next.
type ActionKind int

const (
	// ActIdle means nothing is due yet.
	ActIdle ActionKind = iota
	// ActProbe run the adapter's health probe.
	ActProbe
	// ActRemedy apply the next deterministic remedy.
	ActRemedy
	// ActSearch run the deterministic upstream search.
	ActSearch
	// ActAskModel run the restricted search through a model.
	ActAskModel
	// ActSandboxPatch run the sandboxed patch stage.
	ActSandboxPatch
	// ActNotify report to the channel.
	ActNotify
)

func (a ActionKind) String() string {
	switch a {
	case ActIdle:
		return "idle"
	case ActProbe:
		return "probe"
	case ActRemedy:
		return "remedy"
	case ActSearch:
		return "search"
	case ActAskModel:
		return "ask-model"
	case ActSandboxPatch:
		return "sandbox-patch"
	case ActNotify:
		return "notify"
	default:
		return "unknown"
	}
}

// Action is the decision: what to do, and which incident it belongs to.
type Action struct {
	Kind     ActionKind
	Phase    Phase
	Incident string
	// Detail carries the production error back into a patch retry, or the
	// reason for a notification.
	Detail string
}

// NextPhase is the escalation step after a phase spends its budget.
func NextPhase(p Phase) Phase {
	switch p {
	case PhaseDetect:
		return PhaseRecover
	case PhasePatchLLM:
		return PhaseDetect
	case PhaseRecover:
		return PhaseSearchDeterministic
	case PhaseSearchDeterministic:
		return PhaseSearchLLM
	case PhaseSearchLLM:
		return PhasePatchLLM
	default:
		return PhaseDetect
	}
}

// phaseAction maps a phase to the work it does.
func phaseAction(p Phase) ActionKind {
	switch p {
	case PhaseDetect:
		return ActProbe
	case PhaseRecover:
		return ActRemedy
	case PhaseSearchDeterministic:
		return ActSearch
	case PhaseSearchLLM:
		return ActAskModel
	case PhasePatchLLM:
		return ActSandboxPatch
	default:
		return ActProbe
	}
}

// Step is the whole phase machine: a pure function from the current session,
// one observed event, the clock and the budgets to the next session and the
// single action the shell should take. It performs no I/O and never reads a
// clock of its own.
func Step(s Session, ev Event, now time.Time, b Budgets) (Session, Action, error) {
	if s.Version == 0 {
		s.Version = SessionVersion
	}
	if s.Version > SessionVersion {
		return s, Action{}, fmt.Errorf("unknown session version %d", s.Version)
	}
	switch ev.Kind {
	case EvProbePassed:
		return probePassed(s, ev, now, b), Action{Kind: ActIdle, Phase: PhaseDetect}, nil
	case EvProbeFailed:
		next := probeFailed(s, ev, now, b)
		return next, nextAction(next), nil
	case EvAttemptSucceeded:
		return attemptSucceeded(s, ev, now, b), Action{
			Kind: ActNotify, Phase: PhaseDetect, Incident: ev.Incident,
			Detail: "repair succeeded in phase " + s.Phase.String(),
		}, nil
	case EvAttemptFailed:
		return attemptFailed(s, ev, now, b)
	case EvRolledBack:
		return rolledBack(s, ev, now, b)
	default:
		return s, Action{}, errors.New("unknown event")
	}
}

// nextAction is the action for the session as it now stands, or idle when the
// next attempt is not due yet.
func nextAction(s Session) Action {
	return Action{Kind: phaseAction(s.Phase), Phase: s.Phase, Incident: s.Incident}
}

func probePassed(s Session, _ Event, now time.Time, b Budgets) Session {
	recovered := s.Incident != "" || s.ConsecutiveFailures > 0
	if recovered {
		// A recovered incident is reported once, by the caller's notify action.
		s.Status = "recovered"
	}
	s.Phase = PhaseDetect
	s.Attempts = 0
	s.ConsecutiveFailures = 0
	s.Incident = ""
	s.NextDue = now.Add(b.DetectEvery)
	return s
}

func probeFailed(s Session, ev Event, now time.Time, _ Budgets) Session {
	s.ConsecutiveFailures++
	if s.Incident == "" {
		s.Incident = ev.Incident
	}
	// A client-side failure is never a solver bug: it stays in the deterministic
	// phases and must not trigger an upstream code search.
	s.Phase = PhaseRecover
	s.Attempts = 0
	s.NextDue = now
	return s
}

func attemptSucceeded(s Session, _ Event, now time.Time, b Budgets) Session {
	s.Phase = PhaseDetect
	s.Attempts = 0
	s.Incident = ""
	s.NextDue = now.Add(b.DetectEvery)
	return s
}

func attemptFailed(s Session, _ Event, now time.Time, b Budgets) (Session, Action, error) {
	s.Attempts++
	if s.Attempts >= b.Attempts(s.Phase) {
		next := NextPhase(s.Phase)
		s.Attempts = 0
		if next == PhaseDetect {
			// Phase 4 spent its production patches: stop, tell a human, and close
			// the incident so the loop starts clean from phase 0.
			incident := s.Incident
			s.Phase = PhaseDetect
			s.Incident = ""
			s.NextDue = now.Add(b.DetectEvery)
			return s, Action{
				Kind: ActNotify, Phase: PhaseDetect, Incident: incident,
				Detail: "autorepair gave up after " + itoa(b.Attempts(PhasePatchLLM)) + " production patches",
			}, nil
		}
		s.Phase = next
		s.NextDue = now
		return s, nextAction(s), nil
	}
	s.NextDue = now.Add(b.Interval(s.Phase))
	return s, Action{Kind: ActIdle, Phase: s.Phase, Incident: s.Incident}, nil
}

// rolledBack feeds the production error back into a fresh patch attempt.
func rolledBack(s Session, ev Event, now time.Time, b Budgets) (Session, Action, error) {
	s.Phase = PhasePatchLLM
	s.Attempts++
	if s.Attempts >= b.PatchAttempts {
		s.Phase = PhaseDetect
		s.Attempts = 0
		s.NextDue = now.Add(b.DetectEvery)
		return s, Action{
			Kind: ActNotify, Phase: PhaseDetect, Incident: s.Incident,
			Detail: "rolled back " + itoa(s.Attempts) + " times; giving up",
		}, nil
	}
	s.NextDue = now
	return s, Action{
		Kind: ActSandboxPatch, Phase: PhasePatchLLM, Incident: s.Incident,
		Detail: ev.Production,
	}, nil
}

func itoa(n int) string { return fmt.Sprintf("%d", n) }
