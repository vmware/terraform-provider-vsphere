// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package vsphere

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// A CPU or memory change in the same apply sets reboot_required, and
// extra_config_reboot_required = false must not cancel it: the machine has to
// be shut down before the reconfigure, or vCenter rejects the change.
func TestExpandExtraConfigKeepsARebootAnotherChangeAskedFor(t *testing.T) {
	d := schema.TestResourceDataRaw(t, Provider().ResourcesMap["vsphere_virtual_machine"].Schema, map[string]interface{}{
		"extra_config": map[string]interface{}{
			"svga.present": "FALSE",
		},
		"extra_config_reboot_required": false,
	})
	// What expandCPUCountConfig does when num_cpus changes without hot add.
	if err := d.Set("reboot_required", true); err != nil {
		t.Fatalf("setting reboot_required: %s", err)
	}

	expandExtraConfig(d)

	if !d.Get("reboot_required").(bool) {
		t.Fatal("extra_config_reboot_required = false cancelled the reboot a CPU or memory change needs")
	}
}
