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

package internal

import (
	"errors"
	"testing"

	. "github.com/onsi/gomega"
	pb "go.etcd.io/etcd/api/v3/etcdserverpb"
	clientv3 "go.etcd.io/etcd/client/v3"

	clusterv1 "sigs.k8s.io/cluster-api/api/core/v1beta2"
	"sigs.k8s.io/cluster-api/controlplane/kubeadm/internal/etcd"
	fake2 "sigs.k8s.io/cluster-api/controlplane/kubeadm/internal/etcd/fake"
)

func TestForwardEtcdLeadershipForRemediation(t *testing.T) {
	const (
		machineMemberID   = uint64(101)
		candidateMemberID = uint64(202)
	)
	members := &clientv3.MemberListResponse{
		Members: []*pb.Member{
			{Name: "machine-node", ID: machineMemberID},
			{Name: "candidate-node", ID: candidateMemberID},
		},
	}
	candidate := defaultMachine(func(m *clusterv1.Machine) {
		m.Status.NodeRef.Name = "candidate-node"
	})
	leaderUnreachable := errors.New("leader unreachable")

	tests := []struct {
		name                 string
		machine              *clusterv1.Machine
		remediation          bool
		firstAvailableClient *etcd.Client
		firstAvailableErr    error
		leaderClient         *etcd.Client
		leaderErr            error
		expectErr            error
		expectAnyErr         bool
	}{
		{
			name:        "remediation: machine hosts the etcd leader, the leader is not contacted",
			machine:     defaultMachine(),
			remediation: true,
			firstAvailableClient: &etcd.Client{
				EtcdClient: &fake2.FakeEtcdClient{MemberListResponse: members},
				LeaderID:   machineMemberID,
			},
			leaderErr: leaderUnreachable,
			expectErr: ErrRemediationNodeIsEtcdLeader,
		},
		{
			name: "remediation: machine is not an etcd member, the leader is not contacted",
			machine: defaultMachine(func(m *clusterv1.Machine) {
				m.Status.NodeRef.Name = "not-a-member"
			}),
			remediation: true,
			firstAvailableClient: &etcd.Client{
				EtcdClient: &fake2.FakeEtcdClient{MemberListResponse: members},
				LeaderID:   candidateMemberID,
			},
			leaderErr: leaderUnreachable,
			expectErr: ErrRemediationNodeIsEtcdLeader,
		},
		{
			name:        "remediation: machine is a follower, falls through to the leader check which is a no-op",
			machine:     defaultMachine(),
			remediation: true,
			firstAvailableClient: &etcd.Client{
				EtcdClient: &fake2.FakeEtcdClient{MemberListResponse: members},
				LeaderID:   candidateMemberID,
			},
			leaderClient: &etcd.Client{
				EtcdClient: &fake2.FakeEtcdClient{MemberListResponse: members},
				LeaderID:   candidateMemberID,
			},
		},
		{
			name:        "remediation: machine is a follower and the leader is unreachable",
			machine:     defaultMachine(),
			remediation: true,
			firstAvailableClient: &etcd.Client{
				EtcdClient: &fake2.FakeEtcdClient{MemberListResponse: members},
				LeaderID:   candidateMemberID,
			},
			leaderErr:    leaderUnreachable,
			expectAnyErr: true,
		},
		{
			name:              "remediation: no etcd member reachable",
			machine:           defaultMachine(),
			remediation:       true,
			firstAvailableErr: errors.New("no etcd member reachable"),
			expectAnyErr:      true,
		},
		{
			name:        "remediation: failed to list etcd members",
			machine:     defaultMachine(),
			remediation: true,
			firstAvailableClient: &etcd.Client{
				EtcdClient: &fake2.FakeEtcdClient{MemberListError: errors.New("cannot get etcd members")},
			},
			expectAnyErr: true,
		},
		{
			name:        "not remediation: an unreachable leader still fails (upstream behavior)",
			machine:     defaultMachine(),
			remediation: false,
			firstAvailableClient: &etcd.Client{
				EtcdClient: &fake2.FakeEtcdClient{MemberListResponse: members},
				LeaderID:   machineMemberID,
			},
			leaderErr:    leaderUnreachable,
			expectAnyErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := NewWithT(t)
			w := &Workload{
				etcdClientGenerator: &fakeEtcdClientGenerator{
					forNodesClient:  tt.firstAvailableClient,
					forNodesErr:     tt.firstAvailableErr,
					forLeaderClient: tt.leaderClient,
					forLeaderErr:    tt.leaderErr,
				},
			}

			err := w.ForwardEtcdLeadership(ctx, tt.machine, candidate, nil, tt.remediation)
			switch {
			case tt.expectErr != nil:
				g.Expect(err).To(MatchError(tt.expectErr))
			case tt.expectAnyErr:
				g.Expect(err).To(HaveOccurred())
				g.Expect(errors.Is(err, ErrRemediationNodeIsEtcdLeader)).To(BeFalse())
			default:
				g.Expect(err).ToNot(HaveOccurred())
			}
			if tt.leaderClient != nil {
				g.Expect(tt.leaderClient.EtcdClient.(*fake2.FakeEtcdClient).MovedLeader).To(BeEquivalentTo(0))
			}
		})
	}
}
