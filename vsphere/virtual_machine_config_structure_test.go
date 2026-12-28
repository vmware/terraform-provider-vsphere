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

// testVirtualMachineUpdateData returns resource data for an update of an
// existing virtual machine from the before configuration to the after
// configuration. reboot_required starts false, as it does after a read.
func testVirtualMachineUpdateData(t *testing.T, before, after map[string]interface{}) *schema.ResourceData {
	t.Helper()
	ctx := context.Background()
	sm := schema.InternalMap(resourceVSphereVirtualMachine().Schema)

	createDiff, err := sm.Diff(ctx, nil, terraform.NewResourceConfigRaw(before), nil, nil, true)
	if err != nil {
		t.Fatalf("error building the create diff: %s", err)
	}
	created, err := sm.Data(nil, createDiff)
	if err != nil {
		t.Fatalf("error building the created resource data: %s", err)
	}
	created.SetId("42000000-0000-0000-0000-000000000000")
	if err := created.Set("reboot_required", false); err != nil {
		t.Fatalf("error setting reboot_required: %s", err)
	}
	state := created.State()

	updateDiff, err := sm.Diff(ctx, state, terraform.NewResourceConfigRaw(after), nil, nil, true)
	if err != nil {
		t.Fatalf("error building the update diff: %s", err)
	}
	d, err := sm.Data(state, updateDiff)
	if err != nil {
		t.Fatalf("error building the updated resource data: %s", err)
	}
	return d
}

func TestExpandExtraConfigRebootRequired(t *testing.T) {
	cases := []struct {
		name   string
		before map[string]interface{}
		after  map[string]interface{}
		want   bool
	}{
		{
			name: "CPU, memory and extra_config change, override off: keeps the restart the CPU and memory change needs",
			before: map[string]interface{}{
				"num_cpus":                     1,
				"memory":                       1024,
				"extra_config":                 map[string]interface{}{"guestinfo.test": "a"},
				"extra_config_reboot_required": false,
			},
			after: map[string]interface{}{
				"num_cpus":                     2,
				"memory":                       2048,
				"extra_config":                 map[string]interface{}{"guestinfo.test": "b"},
				"extra_config_reboot_required": false,
			},
			want: true,
		},
		{
			name: "extra_config change alone, override off: no restart",
			before: map[string]interface{}{
				"num_cpus":                     1,
				"memory":                       1024,
				"extra_config":                 map[string]interface{}{"guestinfo.test": "a"},
				"extra_config_reboot_required": false,
			},
			after: map[string]interface{}{
				"num_cpus":                     1,
				"memory":                       1024,
				"extra_config":                 map[string]interface{}{"guestinfo.test": "b"},
				"extra_config_reboot_required": false,
			},
			want: false,
		},
		{
			name: "extra_config change alone, override at its default: restart",
			before: map[string]interface{}{
				"num_cpus":     1,
				"memory":       1024,
				"extra_config": map[string]interface{}{"guestinfo.test": "a"},
			},
			after: map[string]interface{}{
				"num_cpus":     1,
				"memory":       1024,
				"extra_config": map[string]interface{}{"guestinfo.test": "b"},
			},
			want: true,
		},
		{
			name: "CPU and memory change alone, override off: restart",
			before: map[string]interface{}{
				"num_cpus":                     1,
				"memory":                       1024,
				"extra_config":                 map[string]interface{}{"guestinfo.test": "a"},
				"extra_config_reboot_required": false,
			},
			after: map[string]interface{}{
				"num_cpus":                     2,
				"memory":                       2048,
				"extra_config":                 map[string]interface{}{"guestinfo.test": "a"},
				"extra_config_reboot_required": false,
			},
			want: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := testVirtualMachineUpdateData(t, tc.before, tc.after)

			// The same order as expandVirtualMachineConfigSpec.
			expandCPUCountConfig(d)
			expandMemorySizeConfig(d)
			expandExtraConfig(d)

			if got := d.Get("reboot_required").(bool); got != tc.want {
				t.Errorf("reboot_required = %t, want %t", got, tc.want)
			}
		})
	}
}
