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
	"strings"
	"time"

	"github.com/medik8s/common/pkg/boundary"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	machinev1beta1 "github.com/openshift/api/machine/v1beta1"

	"github.com/medik8s/machine-deletion-remediation/v5/api/v1alpha1"
)

// The trusted-namespace boundary (CVE-2026-133354): MachineDeletionRemediation
// CRs outside the trusted namespaces (the operator's own namespace -
// defaultNamespace in this suite - plus the openshift-workload-availability
// prefix) are ignored before any side effect, most importantly before the
// Machine lookup and deletion the CR name drives.
var _ = Describe("MDR trusted-namespace boundary", func() {
	const foreignNamespace = "mdr-boundary-tenant-ns"
	const trustedPrefixNamespace = "openshift-workload-availability-eu"

	// Unique fixture names: the suite runs with randomized spec order against
	// one envtest API server, so reusing the Reconciliation context's
	// "machine-set-x"/"worker-node-x" names would interfere with specs that
	// assert those Machines are (not) deleted.
	const (
		boundaryNodeName        = "boundary-worker-node"
		boundaryMachineName     = "boundary-worker-node-machine"
		boundaryMachineSetName_ = "boundary-machine-set"
	)

	var workerNode *corev1.Node
	var workerMachine *machinev1beta1.Machine
	var machineSet *machinev1beta1.MachineSet

	ensureNamespace := func(name string) {
		ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: name}}
		if err := k8sClient.Create(context.Background(), ns); err != nil {
			Expect(apierrors.IsAlreadyExists(err)).To(BeTrue(), "failed to create namespace %s: %v", name, err)
		}
	}

	// setupRemediationTarget builds the full chain a honored CR acts on: a
	// MachineSet, a Machine owned by it, and a Node pointing at that Machine.
	setupRemediationTarget := func() {
		machineSet = createMachineSet(boundaryMachineSetName_, 1)
		workerMachine = createMachineWithOwner(boundaryMachineName, machineSet)
		workerNode = createNodeWithMachine(boundaryNodeName, workerMachine)

		Expect(k8sClient.Create(context.Background(), machineSet)).To(Succeed())
		Expect(k8sClient.Create(context.Background(), workerMachine)).To(Succeed())
		Expect(k8sClient.Create(context.Background(), workerNode)).To(Succeed())

		DeferCleanup(k8sClient.Delete, machineSet)
		DeferCleanup(k8sClient.Delete, workerNode)
		// The Machine is expected to be deleted by the trusted-path test, so
		// do not error if it is already gone.
		DeferCleanup(deleteIgnoreNotFound(), workerMachine)
	}

	BeforeEach(func() {
		ensureNamespace(foreignNamespace)
		ensureNamespace(trustedPrefixNamespace)

		// The pre-existing verifyEvents helper treats any event left in the
		// shared recorder as evidence for or against its expectations, so
		// every spec in this suite drains the channel before it ends. Start
		// from an empty channel anyway: a spec that runs before this one
		// under Ginkgo's randomized ordering cannot be assumed to have
		// drained it, and the boundary specs assert event absences
		// (RemediationStarted) whose leftovers would fail them.
		for {
			select {
			case <-fakeRecorder.Events:
				continue
			default:
			}
			break
		}
	})

	Context("CR created in an untrusted namespace", func() {
		var boundaryMDR *v1alpha1.MachineDeletionRemediation

		BeforeEach(func() {
			setupRemediationTarget()
			boundaryMDR = createRemediationOwnedByNHC(boundaryNodeName)
			boundaryMDR.Namespace = foreignNamespace
			Expect(k8sClient.Create(context.Background(), boundaryMDR)).To(Succeed())
			DeferCleanup(k8sClient.Delete, boundaryMDR)
		})

		It("is ignored: no machine deletion, no conditions, boundary warning event", func() {
			By("a boundary warning event is emitted on the CR")
			verifyBoundaryEvent(boundary.EventReasonUntrustedNamespace, "only trusted namespaces are allowed")

			By("no Machine is deleted")
			verifyMachineNotDeleted(boundaryMachineName)

			By("no status conditions are ever set")
			Consistently(func() ([]metav1.Condition, error) {
				current := &v1alpha1.MachineDeletionRemediation{}
				err := k8sClient.Get(context.Background(), client.ObjectKeyFromObject(boundaryMDR), current)
				return current.Status.Conditions, err
			}, 5*time.Second, 250*time.Millisecond).Should(BeEmpty())

			By("no remediation event is emitted")
			// verifyEvents drains the recorder, so it runs last.
			verifyEvents([]expectedEvent{
				{corev1.EventTypeNormal, "RemediationStarted", "Remediation started", false},
			})
		})
	})

	Context("CR created in a trusted platform prefix namespace", func() {
		var boundaryMDR *v1alpha1.MachineDeletionRemediation

		BeforeEach(func() {
			setupRemediationTarget()
			boundaryMDR = createRemediationOwnedByNHC(boundaryNodeName)
			boundaryMDR.Namespace = trustedPrefixNamespace
			Expect(k8sClient.Create(context.Background(), boundaryMDR)).To(Succeed())
			DeferCleanup(k8sClient.Delete, boundaryMDR)
		})

		It("is honored like the operator namespace", func() {
			By("the Machine backing the target node is deleted")
			verifyMachineIsDeleted(boundaryMachineName)

			// Consume the remediation event this spec produces, and with it
			// the whole recorder: verifyEvents drains the shared channel for
			// a full second of silence, so ending the spec here leaves it
			// empty. Without this, the RemediationStarted emitted by the
			// machine deletion leaks into whichever spec runs next, and
			// specs that assert the event is absent (Sunny Flows / node
			// does not exist) see the leftover and fail.
			By("the remediation-started event is emitted, proving the reconciler ran to the deletion step")
			verifyEvents([]expectedEvent{
				{corev1.EventTypeNormal, "RemediationStarted", "Remediation started", true},
			})
		})
	})
})

// verifyBoundaryEvent matches events emitted by the boundary gate, which
// (unlike MDR's own events) do not carry the "[remediation]" message prefix.
func verifyBoundaryEvent(reason, messageSubstring string) {
	EventuallyWithOffset(1, func() bool {
		return isBoundaryEventOccurred(reason, messageSubstring)
	}, 5*time.Second, 250*time.Millisecond).Should(BeTrue())
}

func isBoundaryEventOccurred(reason, messageSubstring string) bool {
	match := false
	// Unmatched events are collected in test-owned storage: sizing a buffer
	// from a live channel would deadlock the drain loop if the recorder
	// emits more events while we are draining it.
	var unmatched []string
	for {
		select {
		case event := <-fakeRecorder.Events:
			if strings.Contains(event, reason) && strings.Contains(event, messageSubstring) {
				match = true
			} else {
				unmatched = append(unmatched, event)
			}
		default:
			// Restore non-blockingly: the channel was just drained of exactly
			// these events, so this only hits the default branch if a
			// concurrent producer filled it again mid-restore.
			for _, e := range unmatched {
				select {
				case fakeRecorder.Events <- e:
				default:
				}
			}
			return match
		}
	}
}
