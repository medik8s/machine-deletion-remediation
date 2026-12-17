package controller

import (
	"context"

	"github.com/medik8s/common/pkg/boundary"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	appv1alpha1 "github.com/medik8s/machine-deletion-remediation/v5/api/v1alpha1"
)

// GatedReconciler wraps the MachineDeletionRemediation reconciler with the
// trusted-namespace boundary (CVE-2026-133354): a MachineDeletionRemediation
// CR outside the trusted namespaces (the operator's own namespace plus the
// openshift-workload-availability prefix) is ignored before any side effect -
// most importantly before the Machine lookup and deletion the CR name drives.
//
// It lives in its own file so backports do not have to modify
// MachineDeletionRemediationReconciler.Reconcile itself: SetupWithManager
// installs the wrapper and Reconcile stays byte-identical to the pre-fix
// code, which keeps the cherry-pick conflict surface to a struct field, this
// file, and a one-line SetupWithManager change.
type GatedReconciler struct {
	// Gate enforces the trusted-namespace boundary. Required: reconciling
	// without it fails closed rather than trusting everything.
	Gate *boundary.Gate
	// Reader fetches the gated CR. Usually the wrapped reconciler's client.
	Reader client.Reader
	// Next is the wrapped reconciler.
	Next reconcile.Reconciler
}

var _ reconcile.Reconciler = &GatedReconciler{}

// Reconcile enforces the boundary and delegates. A foreign-namespace CR is
// ignored (the Gate already emitted a warning event on it).
//
// NotFound returns immediately instead of delegating: the wrapped reconciler
// would re-fetch the CR, and a CR created in that gap would be processed
// ungated. A fresh CREATE event always queues a new reconcile, and that
// reconcile runs the gate first - so nothing is lost by returning here (the
// wrapped path only logs "already deleted" for a missing CR).
func (r *GatedReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	if r.Gate == nil {
		return ctrl.Result{}, errGateNotWired
	}
	mdr := &appv1alpha1.MachineDeletionRemediation{}
	if err := r.Reader.Get(ctx, req.NamespacedName, mdr); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}
	if err := r.Gate.Check(ctx, mdr); err != nil {
		if isUntrusted(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}
	return r.Next.Reconcile(ctx, req)
}
