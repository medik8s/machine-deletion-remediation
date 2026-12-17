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

package controller

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/medik8s/common/pkg/boundary"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"

	machinev1 "github.com/openshift/api/machine/v1"
	_ "github.com/openshift/api/machine/v1/zz_generated.crd-manifests"
	machinev1beta1 "github.com/openshift/api/machine/v1beta1"
	_ "github.com/openshift/api/machine/v1beta1/zz_generated.crd-manifests"

	"github.com/medik8s/machine-deletion-remediation/v5/api/v1alpha1"
	//+kubebuilder:scaffold:imports
)

// These tests use Ginkgo (BDD-style Go testing framework). Refer to
// http://onsi.github.io/ginkgo/ to learn more about Ginkgo.

var (
	cclient      customClient
	k8sClient    client.Client
	testEnv      *envtest.Environment
	ctx          context.Context
	cancel       context.CancelFunc
	plogs        *peekLogger
	fakeRecorder *record.FakeRecorder
)

// peekLogger allows to inspect operator's log for testing purpose.
type peekLogger struct {
	logs []string
}

func (p *peekLogger) Write(b []byte) (n int, err error) {
	n, err = GinkgoWriter.Write(b)
	if err != nil {
		return n, err
	}
	p.logs = append(p.logs, string(b))
	return n, err
}

func (p *peekLogger) Contains(s string) bool {
	for _, log := range p.logs {
		if strings.Contains(log, s) {
			return true
		}
	}
	return false
}

func (p *peekLogger) Clear() {
	p.logs = make([]string, 0)
}

// customClient is a Client that can simulate errors
type customClient struct {
	client.Client
	onDeleteError error
}

func (c *customClient) Delete(ctx context.Context, obj client.Object, opts ...client.DeleteOption) error {
	if c.onDeleteError != nil {
		return c.onDeleteError
	}
	return c.Client.Delete(ctx, obj, opts...)
}

func TestAPIs(t *testing.T) {
	RegisterFailHandler(Fail)

	RunSpecs(t, "Controller Suite")
}

var _ = BeforeSuite(func() {
	plogs = &peekLogger{logs: make([]string, 0)}
	logf.SetLogger(zap.New(zap.WriteTo(plogs), zap.UseDevMode(true)))

	By("bootstrapping test environment")
	testEnv = &envtest.Environment{
		CRDDirectoryPaths: []string{
			filepath.Join("..", "..", "config", "crd", "bases"),
			filepath.Join("..", "..", "vendor", "github.com", "openshift", "api", "machine", "v1beta1", "zz_generated.crd-manifests", "0000_10_machine-api_01_machinehealthchecks.crd.yaml"),
			filepath.Join("..", "..", "vendor", "github.com", "openshift", "api", "machine", "v1beta1", "zz_generated.crd-manifests", "0000_10_machine-api_01_machines-Default.crd.yaml"),
			filepath.Join("..", "..", "vendor", "github.com", "openshift", "api", "machine", "v1beta1", "zz_generated.crd-manifests", "0000_10_machine-api_01_machinesets-Default.crd.yaml"),
			filepath.Join("..", "..", "vendor", "github.com", "openshift", "api", "machine", "v1", "zz_generated.crd-manifests", "0000_10_control-plane-machine-set_01_controlplanemachinesets-Default.crd.yaml"),
		},
		ErrorIfCRDPathMissing: true,
	}

	cfg, err := testEnv.Start()
	Expect(err).NotTo(HaveOccurred())
	Expect(cfg).NotTo(BeNil())

	err = v1alpha1.AddToScheme(scheme.Scheme)
	Expect(err).NotTo(HaveOccurred())

	//+kubebuilder:scaffold:scheme

	k8sManager, err := ctrl.NewManager(cfg, ctrl.Options{
		Scheme: scheme.Scheme,
	})
	Expect(err).ToNot(HaveOccurred())

	k8sClient = k8sManager.GetClient()
	Expect(k8sClient).ToNot(BeNil())

	ns := &corev1.Namespace{}
	ns.SetName(machineNamespace)
	Expect(k8sClient.Create(context.Background(), ns)).To(Succeed())

	cclient = customClient{Client: k8sClient}

	fakeRecorder = record.NewFakeRecorder(30)

	// The trusted-namespace boundary mirrors a deployment on defaultNamespace:
	// existing tests place CRs there, which is therefore trusted as the
	// operator namespace. openshift-machine-api is trusted like in
	// cmd/boundary_setup.go: MachineHealthCheck creates MDR CRs there.
	boundaryTrust, err := boundary.NewTrust(defaultNamespace,
		boundary.WithTrustedNamespaces(machineNamespace))
	Expect(err).ToNot(HaveOccurred())
	boundaryGate, err := boundary.NewGate(boundaryTrust,
		boundary.WithClient(k8sClient),
		boundary.WithRecorder(fakeRecorder),
		boundary.WithKind("MachineDeletionRemediation"),
	)
	Expect(err).ToNot(HaveOccurred())

	err = (&MachineDeletionRemediationReconciler{
		Client:   &cclient,
		Log:      ctrl.Log.WithName("controllers").WithName("machine-deletion-controller"),
		Recorder: fakeRecorder,
		Gate:     boundaryGate,
	}).SetupWithManager(k8sManager)
	Expect(err).ToNot(HaveOccurred())

	go func() {
		defer GinkgoRecover()
		ctx, cancel = context.WithCancel(ctrl.SetupSignalHandler())
		err = k8sManager.Start(ctx)
		Expect(err).ToNot(HaveOccurred())
	}()

	Expect(machinev1.AddToScheme(cclient.Scheme())).ToNot(HaveOccurred())
	Expect(machinev1beta1.AddToScheme(cclient.Scheme())).ToNot(HaveOccurred())
})

var _ = AfterSuite(func() {
	By("tearing down the test environment")
	cancel()
	err := testEnv.Stop()
	Expect(err).NotTo(HaveOccurred())
})
