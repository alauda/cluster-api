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

package clusterresourceset

import (
	"context"
	"errors"
	"testing"

	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	addonsv1 "sigs.k8s.io/cluster-api/api/addons/v1beta2"
	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"
	"sigs.k8s.io/cluster-api/pkg/standby"
)

type crsStandbyDetector struct {
	standby bool
	err     error
}

func (d crsStandbyDetector) IsStandby(context.Context) (bool, error) {
	return d.standby, d.err
}

func TestFilterClustersForStandby(t *testing.T) {
	testCases := []struct {
		name            string
		detector        standby.Detector
		clusters        []*clusterv1.Cluster
		expectedNames   []string
		expectedSkipped bool
		expectError     bool
	}{
		{
			name:          "no detector returns all clusters",
			detector:      nil,
			clusters:      []*clusterv1.Cluster{{ObjectMeta: metav1.ObjectMeta{Name: standby.GlobalClusterName}}, {ObjectMeta: metav1.ObjectMeta{Name: "business"}}},
			expectedNames: []string{standby.GlobalClusterName, "business"},
		},
		{
			name:          "active returns all clusters",
			detector:      crsStandbyDetector{},
			clusters:      []*clusterv1.Cluster{{ObjectMeta: metav1.ObjectMeta{Name: standby.GlobalClusterName}}, {ObjectMeta: metav1.ObjectMeta{Name: "business"}}},
			expectedNames: []string{standby.GlobalClusterName, "business"},
		},
		{
			name:            "standby returns global cluster only",
			detector:        crsStandbyDetector{standby: true},
			clusters:        []*clusterv1.Cluster{{ObjectMeta: metav1.ObjectMeta{Name: standby.GlobalClusterName}}, {ObjectMeta: metav1.ObjectMeta{Name: "business"}}},
			expectedNames:   []string{standby.GlobalClusterName},
			expectedSkipped: true,
		},
		{
			name:            "standby returns empty without global cluster",
			detector:        crsStandbyDetector{standby: true},
			clusters:        []*clusterv1.Cluster{{ObjectMeta: metav1.ObjectMeta{Name: "business"}}},
			expectedNames:   []string{},
			expectedSkipped: true,
		},
		{
			name:        "detector error fails closed",
			detector:    crsStandbyDetector{err: errors.New("detector error")},
			clusters:    []*clusterv1.Cluster{{ObjectMeta: metav1.ObjectMeta{Name: standby.GlobalClusterName}}},
			expectError: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			g := NewWithT(t)
			r := &Reconciler{StandbyDetector: tc.detector}

			clusters, skipped, err := r.filterClustersForStandby(context.Background(), tc.clusters)
			if tc.expectError {
				g.Expect(err).To(HaveOccurred())
				return
			}
			g.Expect(err).NotTo(HaveOccurred())

			clusterNames := []string{}
			for _, cluster := range clusters {
				clusterNames = append(clusterNames, cluster.Name)
			}
			g.Expect(clusterNames).To(Equal(tc.expectedNames))
			g.Expect(skipped).To(Equal(tc.expectedSkipped))
		})
	}
}

func TestReconcileDeleteFinalizerForStandby(t *testing.T) {
	newCRS := func() *addonsv1.ClusterResourceSet {
		return &addonsv1.ClusterResourceSet{
			ObjectMeta: metav1.ObjectMeta{
				Name:       "crs",
				Namespace:  metav1.NamespaceDefault,
				Finalizers: []string{addonsv1.ClusterResourceSetFinalizer},
			},
		}
	}

	t.Run("keeps the finalizer and requeues if clusters were skipped in standby", func(t *testing.T) {
		g := NewWithT(t)
		crs := newCRS()
		r := &Reconciler{}

		res, err := r.reconcileDelete(context.Background(), nil, crs, true)
		g.Expect(err).NotTo(HaveOccurred())
		g.Expect(res.RequeueAfter).To(Equal(standby.RequeueAfter))
		g.Expect(crs.Finalizers).To(ContainElement(addonsv1.ClusterResourceSetFinalizer))
	})

	t.Run("removes the finalizer if no cluster was skipped", func(t *testing.T) {
		g := NewWithT(t)
		crs := newCRS()
		r := &Reconciler{}

		res, err := r.reconcileDelete(context.Background(), nil, crs, false)
		g.Expect(err).NotTo(HaveOccurred())
		g.Expect(res.IsZero()).To(BeTrue())
		g.Expect(crs.Finalizers).NotTo(ContainElement(addonsv1.ClusterResourceSetFinalizer))
	})
}
