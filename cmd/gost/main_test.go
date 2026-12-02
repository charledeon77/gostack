package main

import "testing"

func TestUpgradeTargetPackage(t *testing.T) {
	const base = "github.com/charledeon77/gostack-framework/cmd/gost"

	cases := []struct {
		args []string
		want string
	}{
		{nil, base + "@latest"},
		{[]string{}, base + "@latest"},
		{[]string{"latest"}, base + "@latest"},
		{[]string{"v1.0.30"}, base + "@v1.0.30"},
		{[]string{"1.0.30"}, base + "@v1.0.30"},
	}

	for _, tc := range cases {
		if got := upgradeTargetPackage(tc.args); got != tc.want {
			t.Errorf("upgradeTargetPackage(%v) = %q, want %q", tc.args, got, tc.want)
		}
	}
}
