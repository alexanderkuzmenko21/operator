/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package controller

import (
	"context"
	"errors"
	"time"

	"github.com/alexanderkuzmenko21/operator/controller/api/v1alpha1"
	"github.com/alexanderkuzmenko21/operator/controller/internal/provisioner"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
)

const (
	finalizerName   = "demo.example.com/finalizer"
	adoptAnnotation = "demo.example.com/adopt-id"
	pollInterval    = 5 * time.Second
)

// ManagedDatabaseReconciler reconciles a ManagedDatabase object
type ManagedDatabaseReconciler struct {
	client.Client
	Scheme      *runtime.Scheme
	Provisioner *provisioner.Client
}

// +kubebuilder:rbac:groups=demo.example.com,resources=manageddatabases,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=demo.example.com,resources=manageddatabases/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=demo.example.com,resources=manageddatabases/finalizers,verbs=update

func (r *ManagedDatabaseReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	var md v1alpha1.ManagedDatabase
	if err := r.Get(ctx, req.NamespacedName, &md); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	in := Input{
		Deleting:     !md.DeletionTimestamp.IsZero(),
		HasFinalizer: controllerutil.ContainsFinalizer(&md, finalizerName),
		Phase:        md.Status.Phase,
		DatabaseID:   md.Status.DatabaseID,
		AdoptID:      md.Annotations[adoptAnnotation],
	}

	// Look at the API only when the answer can change the decision.
	var remote *provisioner.Database
	if in.DatabaseID != "" && !in.Deleting && !isTerminal(in.Phase) {
		db, err := r.Provisioner.Get(ctx, in.DatabaseID)
		switch {
		case errors.Is(err, provisioner.ErrNotFound):
			in.Remote = &Remote{Missing: true}
		case err != nil:
			return ctrl.Result{}, err // GET is safe to repeat: backoff and retry
		default:
			remote = db
			in.Remote = &Remote{State: db.State}
		}
	}

	action := decide(in)
	log.Info("decided", "action", action, "phase", in.Phase, "databaseID", in.DatabaseID)

	switch action {
	case ActionAddFinalizer:
		controllerutil.AddFinalizer(&md, finalizerName)
		return ctrl.Result{}, r.Update(ctx, &md)

	case ActionCreate:
		return r.create(ctx, &md)

	case ActionMarkUnknown:
		return ctrl.Result{}, r.setStatus(ctx, &md, v1alpha1.PhaseUnknown,
			"create outcome unknown: the database may exist in the API without a known id")

	case ActionAdopt:
		return r.adopt(ctx, &md, in.AdoptID)

	case ActionPoll:
		return ctrl.Result{RequeueAfter: pollInterval}, nil

	case ActionMarkReady:
		md.Status.Endpoint = remote.Endpoint
		return ctrl.Result{}, r.setStatus(ctx, &md, v1alpha1.PhaseReady, "database is ready")

	case ActionMarkFailed:
		msg := "provisioning failed in the API"
		if in.Remote != nil && in.Remote.Missing {
			msg = "database disappeared from the API"
		}
		return ctrl.Result{}, r.setStatus(ctx, &md, v1alpha1.PhaseFailed, msg)

	case ActionDeleteRemote:
		err := r.Provisioner.Delete(ctx, md.Status.DatabaseID)
		if err != nil && !errors.Is(err, provisioner.ErrNotFound) {
			return ctrl.Result{}, err // keep the finalizer, retry with backoff
		}
		return ctrl.Result{}, r.release(ctx, &md)

	case ActionReleaseFinalizer:
		if md.Status.Phase == v1alpha1.PhaseCreating || md.Status.Phase == v1alpha1.PhaseUnknown {
			log.Info("WARNING: releasing without an id, an orphan database may exist in the API", "name", md.Name)
		}
		return ctrl.Result{}, r.release(ctx, &md)
	}
	return ctrl.Result{}, nil
}
func (r *ManagedDatabaseReconciler) create(ctx context.Context, md *v1alpha1.ManagedDatabase) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	// 1. Record the intent BEFORE the call. Status().Update carries the resourceVersion,
	// so a stale cache gives a conflict here and we never reach the POST.
	if err := r.setStatus(ctx, md, v1alpha1.PhaseCreating, "creating the database"); err != nil {
		return ctrl.Result{}, err
	}

	// 2. The call itself.
	db, err := r.Provisioner.Create(ctx, md.Name, md.Spec.Engine, md.Spec.SizeGB)

	// 3. React to what we know about the outcome.
	switch {
	case err == nil:
		// A merge patch without a lock: this is a fact we hold, write it whatever the version.
		base := md.DeepCopy()
		md.Status.DatabaseID = db.ID
		md.Status.Phase = v1alpha1.PhaseProvisioning
		md.Status.Message = "waiting for the API to provision the database"
		if perr := r.Status().Patch(ctx, md, client.MergeFrom(base)); perr != nil {
			log.Error(perr, "DATABASE CREATED BUT THE ID WAS NOT SAVED", "databaseID", db.ID, "name", md.Name)
			return ctrl.Result{}, perr
		}
		return ctrl.Result{RequeueAfter: pollInterval}, nil

	case errors.Is(err, provisioner.ErrRejected):
		return ctrl.Result{}, r.setStatus(ctx, md, v1alpha1.PhaseFailed, "the API rejected the request")

	case errors.Is(err, provisioner.ErrUnavailable):
		// Definitely nothing was created: take the intent back and try again later.
		md.Status.Phase = ""
		md.Status.Message = "the API is unavailable, will retry"
		if uerr := r.Status().Update(ctx, md); uerr != nil {
			return ctrl.Result{}, uerr
		}
		return ctrl.Result{RequeueAfter: pollInterval}, nil

	default:
		return ctrl.Result{}, r.setStatus(ctx, md, v1alpha1.PhaseUnknown, "create outcome unknown: "+err.Error())
	}
}

func (r *ManagedDatabaseReconciler) setStatus(ctx context.Context, md *v1alpha1.ManagedDatabase, phase v1alpha1.Phase, msg string) error {
	md.Status.Phase = phase
	md.Status.Message = msg

	ready := metav1.ConditionFalse
	if phase == v1alpha1.PhaseReady {
		ready = metav1.ConditionTrue
	}
	meta.SetStatusCondition(&md.Status.Conditions, metav1.Condition{
		Type:               "Ready",
		Status:             ready,
		Reason:             string(phase),
		Message:            msg,
		ObservedGeneration: md.Generation,
	})
	return r.Status().Update(ctx, md)
}

func (r *ManagedDatabaseReconciler) release(ctx context.Context, md *v1alpha1.ManagedDatabase) error {
	controllerutil.RemoveFinalizer(md, finalizerName)
	return r.Update(ctx, md)
}

func isTerminal(p v1alpha1.Phase) bool {
	return p == v1alpha1.PhaseReady || p == v1alpha1.PhaseFailed
}

// adopt connects a resource stuck in Unknown to a database a human found by hand.
// Before trusting the id we check that it exists and carries this resource's name.
func (r *ManagedDatabaseReconciler) adopt(ctx context.Context, md *v1alpha1.ManagedDatabase, id string) (ctrl.Result, error) {
	db, err := r.Provisioner.Get(ctx, id)
	switch {
	case errors.Is(err, provisioner.ErrNotFound):
		return ctrl.Result{}, r.setStatus(ctx, md, v1alpha1.PhaseUnknown,
			"adopt-id "+id+" does not exist in the API")
	case err != nil:
		return ctrl.Result{}, err // safe to repeat
	case db.Name != md.Name:
		return ctrl.Result{}, r.setStatus(ctx, md, v1alpha1.PhaseUnknown,
			"adopt-id "+id+" belongs to another database ("+db.Name+")")
	}

	md.Status.DatabaseID = id
	return ctrl.Result{RequeueAfter: pollInterval},
		r.setStatus(ctx, md, v1alpha1.PhaseProvisioning, "adopted existing database "+id)
}

// SetupWithManager sets up the controller with the Manager.
func (r *ManagedDatabaseReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&v1alpha1.ManagedDatabase{}).
		Named("manageddatabase").
		Complete(r)
}
