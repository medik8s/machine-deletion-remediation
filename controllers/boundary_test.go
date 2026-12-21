/*
Copyright 2021.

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

package controllers

import (
	"testing"

	. "github.com/onsi/gomega"

	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestIgnoreUntrustedNamespace(t *testing.T) {
	g := NewWithT(t)
	trust, err := newNamespaceTrust("operator")
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(trust.IsTrusted("openshift-machine-api")).To(BeTrue())
	g.Expect(trust.IsTrusted("openshift-machine-api-other")).To(BeFalse())
	// Pin the default trusted prefix: the prefix itself and its dash
	// forms are trusted, lookalikes without the dash are not.
	g.Expect(trust.IsTrusted("openshift-workload-availability")).To(BeTrue())
	g.Expect(trust.IsTrusted("openshift-workload-availability-tenant")).To(BeTrue())
	g.Expect(trust.IsTrusted("openshift-workload-availabilityevil")).To(BeFalse())
	_, err = newNamespaceTrust("")
	g.Expect(err).To(HaveOccurred())
	// Ignored requests must return before any API call.
	r := &MachineDeletionRemediationReconciler{trust: trust}
	req := ctrl.Request{NamespacedName: client.ObjectKey{Namespace: "tenant", Name: "test"}}
	result, err := r.Reconcile(t.Context(), req)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(result).To(Equal(ctrl.Result{}))
	// A nil trust must fail closed instead of panicking.
	r = &MachineDeletionRemediationReconciler{}
	result, err = r.Reconcile(t.Context(), req)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(result).To(Equal(ctrl.Result{}))
}
