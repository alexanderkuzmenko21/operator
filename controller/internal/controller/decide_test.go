package controller

import (
	"testing"

	"github.com/alexanderkuzmenko21/operator/controller/api/v1alpha1"
	"github.com/alexanderkuzmenko21/operator/controller/internal/provisioner"
)

func TestDecide(t *testing.T) {
	tests := []struct {
		name string
		in   Input
		want Action
	}{
		{
			name: "1. new object gets finalizer",
			in:   Input{},
			want: ActionAddFinalizer,
		},
		{
			name: "2. finalizer present, no phase, no id: create",
			in:   Input{HasFinalizer: true},
			want: ActionCreate,
		},
		{
			name: "3. creating without id: outcome unknown",
			in:   Input{HasFinalizer: true, Phase: v1alpha1.PhaseCreating},
			want: ActionMarkUnknown,
		},
		{
			name: "4. unknown phase without id: do nothing",
			in:   Input{HasFinalizer: true, Phase: v1alpha1.PhaseUnknown},
			want: ActionNothing,
		},
		{
			name: "5. failed phase without id: never create again",
			in:   Input{HasFinalizer: true, Phase: v1alpha1.PhaseFailed},
			want: ActionNothing,
		},
		{
			name: "6. id known, API says PROVISIONING: poll",
			in: Input{HasFinalizer: true, DatabaseID: "db-1", Phase: v1alpha1.PhaseProvisioning,
				Remote: &Remote{State: provisioner.StateProvisioning}},
			want: ActionPoll,
		},
		{
			name: "7. id known, API says READY: mark ready",
			in: Input{HasFinalizer: true, DatabaseID: "db-1", Phase: v1alpha1.PhaseProvisioning,
				Remote: &Remote{State: provisioner.StateReady}},
			want: ActionMarkReady,
		},
		{
			name: "8. id known, API says FAILED: mark failed",
			in: Input{HasFinalizer: true, DatabaseID: "db-1", Phase: v1alpha1.PhaseProvisioning,
				Remote: &Remote{State: provisioner.StateFailed}},
			want: ActionMarkFailed,
		},
		{
			name: "9. id known, API says 404: mark failed, do not recreate",
			in: Input{HasFinalizer: true, DatabaseID: "db-1", Phase: v1alpha1.PhaseProvisioning,
				Remote: &Remote{Missing: true}},
			want: ActionMarkFailed,
		},
		{
			name: "10. id known, not asked the API yet: poll",
			in:   Input{HasFinalizer: true, DatabaseID: "db-1", Phase: v1alpha1.PhaseProvisioning},
			want: ActionPoll,
		},
		{
			name: "11. already ready: do nothing",
			in:   Input{HasFinalizer: true, DatabaseID: "db-1", Phase: v1alpha1.PhaseReady},
			want: ActionNothing,
		},
		{
			name: "12. deleting, no id: release finalizer",
			in:   Input{Deleting: true, HasFinalizer: true},
			want: ActionReleaseFinalizer,
		},
		{
			name: "13. deleting, id known: delete remote",
			in:   Input{Deleting: true, HasFinalizer: true, DatabaseID: "db-1"},
			want: ActionDeleteRemote,
		},
		{
			name: "14. deleting, finalizer already removed: do nothing",
			in:   Input{Deleting: true},
			want: ActionNothing,
		},
		{
			name: "15. unknown phase with adopt id: adopt",
			in:   Input{HasFinalizer: true, Phase: v1alpha1.PhaseUnknown, AdoptID: "db-1"},
			want: ActionAdopt,
		},
		{
			name: "16. failed phase with adopt id: ignore it",
			in:   Input{HasFinalizer: true, Phase: v1alpha1.PhaseFailed, AdoptID: "db-1"},
			want: ActionNothing,
		},
		{
			name: "17. id already known, adopt id is ignored",
			in: Input{HasFinalizer: true, DatabaseID: "db-1", Phase: v1alpha1.PhaseReady,
				AdoptID: "db-2"},
			want: ActionNothing,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := decide(tc.in); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
