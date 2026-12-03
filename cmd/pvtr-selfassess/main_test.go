// SPDX-License-Identifier: Apache-2.0

package main

import "testing"

func TestDefaultVersion(t *testing.T) {
	if version != "dev" {
		t.Fatalf("version = %q, want dev", version)
	}
}

func TestEvaluateCommandFlags(t *testing.T) {
	cmd := evaluateCommand(nil, nil, nil)
	for _, name := range []string{"root", "config", "as-of", "policy", "out"} {
		if cmd.Flags().Lookup(name) == nil {
			t.Errorf("missing flag --%s", name)
		}
	}
}
