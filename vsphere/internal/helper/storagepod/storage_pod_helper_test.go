// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package storagepod

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/vmware/govmomi"
	"github.com/vmware/govmomi/find"
	"github.com/vmware/govmomi/object"
	"github.com/vmware/govmomi/simulator"
	"github.com/vmware/govmomi/vim25"
	"github.com/vmware/govmomi/vim25/types"
)

// TestReconfigureVMTimeout checks that ReconfigureVM uses the timeout of the
// caller, and not a fixed one.
func TestReconfigureVMTimeout(t *testing.T) {
	model := simulator.VPX()
	model.Pod = 1

	simulator.Test(func(ctx context.Context, c *vim25.Client) {
		finder := find.NewFinder(c)
		dc, err := finder.DefaultDatacenter(ctx)
		if err != nil {
			t.Fatal(err)
		}
		finder.SetDatacenter(dc)

		pod, err := finder.DatastoreCluster(ctx, "*")
		if err != nil {
			t.Fatal(err)
		}
		vms, err := finder.VirtualMachineList(ctx, "*")
		if err != nil {
			t.Fatal(err)
		}

		enabled := true
		task, err := object.NewStorageResourceManager(c).ConfigureStorageDrsForPod(ctx, pod, types.StorageDrsConfigSpec{
			PodConfigSpec: &types.StorageDrsPodConfigSpec{Enabled: &enabled},
		}, true)
		if err != nil {
			t.Fatal(err)
		}
		if err := task.Wait(ctx); err != nil {
			t.Fatal(err)
		}

		client := &govmomi.Client{Client: c}
		spec := types.VirtualMachineConfigSpec{}

		err = ReconfigureVM(client, vms[0], spec, pod, time.Nanosecond)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("expected the short timeout to be exceeded, got: %v", err)
		}

		// The simulator returns no recommendation for an empty spec, so an error
		// is expected here too, but not a timeout.
		err = ReconfigureVM(client, vms[0], spec, pod, time.Minute)
		if err == nil || errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("expected an error other than a timeout, got: %v", err)
		}
	}, model)
}
