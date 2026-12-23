package controller

import (
	"github.com/alexanderkuzmenko21/operator/controller/api/v1alpha1"
	"github.com/alexanderkuzmenko21/operator/controller/internal/provisioner"
)

type Action int

const (
	ActionNothing Action = iota
	ActionAddFinalizer
	ActionCreate      // writes the intent to status, THEN calls POST
	ActionMarkUnknown // create outcome is not known, stop and wait for a human
	ActionPoll        // ask the API again later
	ActionMarkReady
	ActionMarkFailed
	ActionDeleteRemote
	ActionReleaseFinalizer
	ActionAdopt
)

func (a Action) String() string {
	return [...]string{
		"Nothing", "AddFinalizer", "Create", "MarkUnknown", "Poll",
		"MarkReady", "MarkFailed", "DeleteRemote", "ReleaseFinalizer", "Adopt",
	}[a]
}

// Remote is what the API told us on this pass. Nil means we did not ask
// (no id yet). Missing means the API answered 404.
type Remote struct {
	Missing bool
	State   string // PROVISIONING, READY, FAILED
}

type Input struct {
	Deleting     bool
	HasFinalizer bool
	Phase        v1alpha1.Phase
	DatabaseID   string
	AdoptID      string // value of the adopt-id annotation, "" if absent
	Remote       *Remote
}

func decide(in Input) Action {
	if in.Deleting {
		switch {
		case !in.HasFinalizer:
			return ActionNothing
		case in.DatabaseID != "":
			return ActionDeleteRemote
		default:
			// no id: nothing we can delete
			return ActionReleaseFinalizer
		}
	}

	if !in.HasFinalizer {
		return ActionAddFinalizer
	}

	if in.DatabaseID == "" {
		switch in.Phase {
		case "":
			return ActionCreate
		case v1alpha1.PhaseCreating:
			// intent was written but we never saw an id: POST may have succeeded
			return ActionMarkUnknown
		case v1alpha1.PhaseUnknown:
			if in.AdoptID != "" {
				return ActionAdopt
			}
			return ActionNothing
		default:
			return ActionNothing // Unknown, Failed: do not create again
		}
	}

	if in.Phase == v1alpha1.PhaseReady || in.Phase == v1alpha1.PhaseFailed {
		return ActionNothing
	}
	if in.Remote == nil {
		return ActionPoll
	}
	switch {
	case in.Remote.Missing:
		return ActionMarkFailed
	case in.Remote.State == provisioner.StateReady:
		return ActionMarkReady
	case in.Remote.State == provisioner.StateFailed:
		return ActionMarkFailed
	default:
		return ActionPoll
	}
}
