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

package main

import (
	"context"
	"os"
	"time"

	"github.com/medik8s/common/pkg/boundary"

	"sigs.k8s.io/controller-runtime/pkg/manager"

	appv1alpha1 "github.com/medik8s/machine-deletion-remediation/v5/api/v1alpha1"
)

// This file owns every line of the trusted-namespace boundary setup
// (CVE-2026-133354) so that backports only need to add a few-line call in
// main() instead of editing it in place.
//
// The boundary: MachineDeletionRemediation CRs are only honored in trusted
// namespaces - the operator's own namespace (from DEPLOYMENT_NAMESPACE) plus
// the openshift-workload-availability prefix. Fail closed: an operator that
// cannot build the boundary refuses to start.
//
// MDR has no admission webhook; the controller-side Gate is the enforcement
// of record (and, here, the only enforcement layer).

// machineAPINamespace is the namespace of the OpenShift machine API
// controllers, including MachineHealthCheck. MHC creates
// MachineDeletionRemediation CRs there when it triggers MDR (see the
// ownerReference handling in the reconciler), so it is trusted like a
// platform namespace: on OpenShift only cluster administrators can create or
// write in it, which is exactly the authority the boundary demands.
const machineAPINamespace = "openshift-machine-api"

// setupBoundary builds the Trust and the controller-side Gate. It exits the
// process when the boundary cannot be determined (fail closed) - an operator
// running without its boundary would honor tenant-created CRs again.
func setupBoundary(mgr manager.Manager) (*boundary.Trust, *boundary.Gate) {
	ns, err := boundary.ResolveOperatorNamespace(boundary.DefaultOperatorNamespaceEnv)
	if err != nil {
		setupLog.Error(err, "failed to get deployed namespace from env var")
		os.Exit(1)
	}
	trust, err := boundary.NewTrust(ns, boundary.WithTrustedNamespaces(machineAPINamespace))
	if err != nil {
		setupLog.Error(err, "failed to build the trusted-namespace boundary")
		os.Exit(1)
	}
	// MDR holds no finalizers on its CRs; the Gate exists so a foreign CR
	// can never reach the Machine lookup and deletion.
	gate, err := boundary.NewGate(trust,
		boundary.WithClient(mgr.GetClient()),
		boundary.WithRecorder(mgr.GetEventRecorderFor("MachineDeletionRemediation")),
		boundary.WithKind("MachineDeletionRemediation"),
	)
	if err != nil {
		setupLog.Error(err, "failed to build the trusted-namespace gate")
		os.Exit(1)
	}
	return trust, gate
}

// runBoundaryPreflight reports MachineDeletionRemediation CRs that the
// boundary is about to start ignoring, so an upgrade surfaces them instead of
// failing as silent remediation timeouts.
func runBoundaryPreflight(mgr manager.Manager, trust *boundary.Trust) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// The API reader reads directly from the API server, so the scan works
	// before the manager's cache has started.
	result, err := boundary.Preflight(ctx, mgr.GetAPIReader(), trust,
		&appv1alpha1.MachineDeletionRemediationList{},
	)
	if err != nil {
		setupLog.Error(err, "failed to scan for MachineDeletionRemediation CRs outside the trusted namespaces")
		return
	}
	if result.HasIgnored() {
		setupLog.Info(result.String())
	}
}
