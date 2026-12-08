/*
Copyright 2026 The Kubernetes Authors.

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
	"github.com/pkg/errors"
	"k8s.io/client-go/tools/record"
	utilptr "k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	controlplanev1 "sigs.k8s.io/cluster-api/api/controlplane/kubeadm/v1beta2"
	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"
	"sigs.k8s.io/cluster-api/controlplane/kubeadm/internal"
	"sigs.k8s.io/cluster-api/util/collections"
	"sigs.k8s.io/cluster-api/util/patch"
)

// TestReconcileUnhealthyMachinesEtcdLeader verifies that remediation goes on when the Machine being remediated
// hosts the etcd leader (ErrRemediationNodeIsEtcdLeader), and is still blocked by other errors.
func TestReconcileUnhealthyMachinesEtcdLeader(t *testing.T) {
	g := NewWithT(t)

	ns, err := env.CreateNamespace(ctx, "ns-etcd-leader")
	g.Expect(err).ToNot(HaveOccurred())
	defer func() {
		g.Expect(env.Cleanup(ctx, ns)).To(Succeed())
	}()

	removeFinalizer := func(g *WithT, m *clusterv1.Machine) {
		patchHelper, err := patch.NewHelper(m, env.GetClient())
		g.Expect(err).ToNot(HaveOccurred())
		m.Finalizers = nil
		g.Expect(patchHelper.Patch(ctx, m)).To(Succeed())
	}

	newControlPlane := func(machines ...*clusterv1.Machine) *internal.ControlPlane {
		controlPlane := &internal.ControlPlane{
			KCP: &controlplanev1.KubeadmControlPlane{
				Spec: controlplanev1.KubeadmControlPlaneSpec{
					Replicas: utilptr.To[int32](3),
					Version:  "v1.19.1",
				},
				Status: controlplanev1.KubeadmControlPlaneStatus{
					Initialization: controlplanev1.KubeadmControlPlaneInitializationStatus{
						ControlPlaneInitialized: utilptr.To(true),
					},
				},
			},
			Cluster:  &clusterv1.Cluster{},
			Machines: collections.FromMachines(machines...),
		}
		controlPlane.EtcdMembers = etcdMembers(controlPlane.Machines)
		return controlPlane
	}

	t.Run("Remediation deletes the unhealthy machine hosting the etcd leader without forwarding leadership", func(t *testing.T) {
		g := NewWithT(t)

		m1 := createMachine(ctx, g, ns.Name, "m1-unhealthy-", withMachineHealthCheckFailed(), withWaitBeforeDeleteFinalizer())
		m2 := createMachine(ctx, g, ns.Name, "m2-healthy-", withHealthyEtcdMember(), withHealthyK8sControlPlane())
		m3 := createMachine(ctx, g, ns.Name, "m3-healthy-", withHealthyEtcdMember(), withHealthyK8sControlPlane())
		controlPlane := newControlPlane(m1, m2, m3)

		workloadCluster := &fakeWorkloadCluster{forwardEtcdLeadershipErr: internal.ErrRemediationNodeIsEtcdLeader}
		r := &KubeadmControlPlaneReconciler{
			Client:            env.GetClient(),
			recorder:          record.NewFakeRecorder(32),
			managementCluster: &fakeManagementCluster{Workload: workloadCluster},
		}
		controlPlane.InjectTestManagementCluster(r.managementCluster)

		ret, err := r.reconcileUnhealthyMachines(ctx, controlPlane)
		g.Expect(err).ToNot(HaveOccurred())
		g.Expect(ret.IsZero()).To(BeFalse()) // Remediation completed, requeue
		g.Expect(workloadCluster.forwardEtcdLeadershipCalled).To(Equal(1))

		g.Expect(env.Get(ctx, client.ObjectKeyFromObject(m1), m1)).To(Succeed())
		g.Expect(m1.DeletionTimestamp.IsZero()).To(BeFalse())

		removeFinalizer(g, m1)
		g.Expect(env.Cleanup(ctx, m1, m2, m3)).To(Succeed())
	})

	t.Run("Remediation is blocked by other errors while forwarding etcd leadership", func(t *testing.T) {
		g := NewWithT(t)

		m1 := createMachine(ctx, g, ns.Name, "m1-unhealthy-", withMachineHealthCheckFailed(), withWaitBeforeDeleteFinalizer())
		m2 := createMachine(ctx, g, ns.Name, "m2-healthy-", withHealthyEtcdMember(), withHealthyK8sControlPlane())
		m3 := createMachine(ctx, g, ns.Name, "m3-healthy-", withHealthyEtcdMember(), withHealthyK8sControlPlane())
		controlPlane := newControlPlane(m1, m2, m3)

		workloadCluster := &fakeWorkloadCluster{forwardEtcdLeadershipErr: errors.New("failed to create etcd client")}
		r := &KubeadmControlPlaneReconciler{
			Client:            env.GetClient(),
			recorder:          record.NewFakeRecorder(32),
			managementCluster: &fakeManagementCluster{Workload: workloadCluster},
		}
		controlPlane.InjectTestManagementCluster(r.managementCluster)

		_, err := r.reconcileUnhealthyMachines(ctx, controlPlane)
		g.Expect(err).To(HaveOccurred())
		g.Expect(workloadCluster.forwardEtcdLeadershipCalled).To(Equal(1))

		g.Expect(env.Get(ctx, client.ObjectKeyFromObject(m1), m1)).To(Succeed())
		g.Expect(m1.DeletionTimestamp.IsZero()).To(BeTrue())

		removeFinalizer(g, m1)
		g.Expect(env.Cleanup(ctx, m1, m2, m3)).To(Succeed())
	})
}
