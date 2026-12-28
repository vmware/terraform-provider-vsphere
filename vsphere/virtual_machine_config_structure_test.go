// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package vsphere

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

func TestSuppressLineEndingDiff(t *testing.T) {
	cases := []struct {
		name     string
		oldValue string
		newValue string
		expected bool
	}{
		{name: "identical", oldValue: "a\nb", newValue: "a\nb", expected: true},
		{name: "empty", oldValue: "", newValue: "", expected: true},
		{name: "crlf in config", oldValue: "a\nb\n", newValue: "a\r\nb\r\n", expected: true},
		{name: "crlf in state", oldValue: "a\r\nb", newValue: "a\nb", expected: true},
		{name: "mixed line endings", oldValue: "a\nb\nc", newValue: "a\r\nb\nc", expected: true},
		{name: "different text", oldValue: "a\nb", newValue: "a\r\nc", expected: false},
		{name: "added line", oldValue: "a\nb", newValue: "a\r\nb\r\n", expected: false},
		{name: "lone carriage return", oldValue: "a\nb", newValue: "a\rb", expected: false},
		{name: "set from empty", oldValue: "", newValue: "a\r\n", expected: false},
		{name: "cleared", oldValue: "a\n", newValue: "", expected: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if actual := suppressLineEndingDiff("annotation", tc.oldValue, tc.newValue, nil); actual != tc.expected {
				t.Fatalf("suppressLineEndingDiff(%q, %q) = %t, want %t", tc.oldValue, tc.newValue, actual, tc.expected)
			}
		})
	}
}

func TestVirtualMachineAnnotationSuppressesLineEndingDiff(t *testing.T) {
	for name, s := range map[string]*schema.Schema{
		"resource":    resourceVSphereVirtualMachine().Schema["annotation"],
		"data source": dataSourceVSphereVirtualMachine().Schema["annotation"],
	} {
		if s.DiffSuppressFunc == nil {
			t.Fatalf("%s: annotation has no DiffSuppressFunc", name)
		}
	}

	// Run a plan through the SDK with only the annotation attribute, so that
	// the resource's CustomizeDiff, which needs a client, is not involved.
	r := &schema.Resource{
		Schema: map[string]*schema.Schema{
			"annotation": schemaVirtualMachineConfigSpec()["annotation"],
		},
	}

	cases := []struct {
		name       string
		state      string
		config     string
		expectDiff bool
	}{
		{name: "crlf config against lf state", state: "line1\nline2\n", config: "line1\r\nline2\r\n", expectDiff: false},
		{name: "lf config against lf state", state: "line1\nline2", config: "line1\nline2", expectDiff: false},
		{name: "changed text with crlf", state: "line1\nline2", config: "line1\r\nline3", expectDiff: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := &terraform.InstanceState{
				ID:         "vm",
				Attributes: map[string]string{"id": "vm", "annotation": tc.state},
			}
			config := terraform.NewResourceConfigRaw(map[string]interface{}{"annotation": tc.config})
			diff, err := r.Diff(context.Background(), state, config, nil)
			if err != nil {
				t.Fatalf("unexpected error: %s", err)
			}
			hasDiff := diff != nil && len(diff.Attributes) > 0
			if hasDiff != tc.expectDiff {
				t.Fatalf("expected diff %t, got %t (%#v)", tc.expectDiff, hasDiff, diff)
			}
		})
	}
}
