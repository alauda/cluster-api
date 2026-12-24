package controllers

import "testing"

func TestShouldReleaseRuntimeLeaseAfterDeletion(t *testing.T) {
	for _, test := range []struct {
		name             string
		current, desired int32
		wantRelease      bool
	}{
		{name: "max surge zero replacement retains lease", current: 3, desired: 3, wantRelease: false},
		{name: "max surge one old machine release", current: 4, desired: 3, wantRelease: true},
		{name: "pure scale down release", current: 4, desired: 2, wantRelease: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := shouldReleaseRuntimeLeaseAfterDeletion(test.current, test.desired); got != test.wantRelease {
				t.Fatalf("shouldReleaseRuntimeLeaseAfterDeletion(%d, %d) = %t, want %t", test.current, test.desired, got, test.wantRelease)
			}
		})
	}
}
