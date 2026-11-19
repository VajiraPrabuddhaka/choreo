// Copyright 2026 The OpenChoreo Authors
// SPDX-License-Identifier: Apache-2.0

package component

import (
	"context"
	"reflect"
	"testing"

	openchoreov1alpha1 "github.com/openchoreo/openchoreo/api/v1alpha1"
)

func workloadOwnedBy(owner openchoreov1alpha1.WorkloadOwner) *openchoreov1alpha1.Workload {
	w := &openchoreov1alpha1.Workload{Spec: openchoreov1alpha1.WorkloadSpec{Owner: owner}}
	w.Namespace = "default"
	return w
}

func TestIndexWorkloadOwner(t *testing.T) {
	component := workloadOwnedBy(openchoreov1alpha1.WorkloadOwner{ProjectName: "shop", ComponentName: "cart"})
	if got := indexWorkloadOwner(component); !reflect.DeepEqual(got, []string{"shop/cart"}) {
		t.Errorf("key of a component's Workload = %v, want [shop/cart]", got)
	}

	agent := workloadOwnedBy(openchoreov1alpha1.WorkloadOwner{ProjectName: "support-desk", AgentName: "support-triage"})
	if got := indexWorkloadOwner(agent); got != nil {
		t.Errorf("key of an agent's Workload = %v, want none", got)
	}
}

func TestListComponentsForWorkload(t *testing.T) {
	r := &Reconciler{}
	component := workloadOwnedBy(openchoreov1alpha1.WorkloadOwner{ProjectName: "shop", ComponentName: "cart"})
	got := r.listComponentsForWorkload(context.Background(), component)
	if len(got) != 1 || got[0].Name != "cart" || got[0].Namespace != "default" {
		t.Errorf("requests for a component's Workload = %v, want default/cart", got)
	}

	agent := workloadOwnedBy(openchoreov1alpha1.WorkloadOwner{ProjectName: "support-desk", AgentName: "support-triage"})
	if got := r.listComponentsForWorkload(context.Background(), agent); len(got) != 0 {
		t.Errorf("requests for an agent's Workload = %v, want none, as no Component owns it", got)
	}
}
