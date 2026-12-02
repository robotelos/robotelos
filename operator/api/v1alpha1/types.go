// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

var (
	// GroupVersion is the API group and version of the resource.
	GroupVersion = schema.GroupVersion{Group: "runtime.robotelos.io", Version: "v1alpha1"}
	// SchemeBuilder registers the types with a scheme.
	SchemeBuilder = runtime.NewSchemeBuilder(addKnownTypes)
	// AddToScheme adds the types to a scheme.
	AddToScheme = SchemeBuilder.AddToScheme
)

func addKnownTypes(scheme *runtime.Scheme) error {
	scheme.AddKnownTypes(GroupVersion, &AgentRuntimePool{}, &AgentRuntimePoolList{})
	metav1.AddToGroupVersion(scheme, GroupVersion)
	return nil
}

// Condition types of an AgentRuntimePool. They describe infrastructure only: a ready pool says
// nothing about whether any agent release is loaded or served.
const (
	ConditionPoolReady              = "PoolReady"
	ConditionCapacityAvailable      = "CapacityAvailable"
	ConditionOperatorReconciling    = "OperatorReconciling"
	ConditionInfrastructureDegraded = "InfrastructureDegraded"
)

// Labels and the finalizer that mark ownership.
const (
	// ManagedByLabel marks a resource the fleet agent's projector created and may change or delete.
	ManagedByLabel = "robotelos.io/managed-by"
	// ManagedByFleetAgent is the value the projector writes.
	ManagedByFleetAgent = "fleet-agent"
	// PoolLabel names the pool on every child object.
	PoolLabel = "robotelos.io/pool"
	// Finalizer makes the operator remove its children before the pool disappears.
	Finalizer = "runtime.robotelos.io/pool-cleanup"
)

// AgentRuntimePoolSpec is infrastructure intent only. The projector is its single writer; it
// carries where the intent came from so drift and staleness can be told apart.
type AgentRuntimePoolSpec struct {
	// Image is the approved runtime image.
	Image string `json:"image"`
	// MinReplicas and MaxReplicas bound the pool; equal values mean a fixed size.
	// +kubebuilder:validation:Minimum=0
	MinReplicas int32 `json:"minReplicas"`
	// +kubebuilder:validation:Minimum=1
	MaxReplicas int32 `json:"maxReplicas"`
	// Resources are the compute resources of one replica.
	// +optional
	Resources corev1.ResourceRequirements `json:"resources,omitempty"`
	// NodeSelector and Tolerations place the pool.
	// +optional
	NodeSelector map[string]string `json:"nodeSelector,omitempty"`
	// +optional
	Tolerations []corev1.Toleration `json:"tolerations,omitempty"`

	// SourceUID, SourceGeneration and SourceDigest identify the intent in the control plane.
	SourceUID        string `json:"sourceUID"`
	SourceGeneration int64  `json:"sourceGeneration"`
	SourceDigest     string `json:"sourceDigest"`
}

// AgentRuntimePoolStatus is written by the operator only.
type AgentRuntimePoolStatus struct {
	// ObservedGeneration is the metadata.generation the operator last acted on.
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// ObservedSourceGeneration is the control plane generation the operator last acted on.
	ObservedSourceGeneration int64 `json:"observedSourceGeneration,omitempty"`
	// ObservedSourceDigest is the control plane digest the operator last acted on.
	ObservedSourceDigest string `json:"observedSourceDigest,omitempty"`
	ReadyReplicas        int32  `json:"readyReplicas,omitempty"`
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// AgentRuntimePool is a shared pool of runtime workers in one fleet. It is not an agent: any
// number of agents from any number of accounts use it, and changing a release never changes it.
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Ready",type=integer,JSONPath=`.status.readyReplicas`
// +kubebuilder:printcolumn:name="Source",type=integer,JSONPath=`.spec.sourceGeneration`
type AgentRuntimePool struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   AgentRuntimePoolSpec   `json:"spec"`
	Status AgentRuntimePoolStatus `json:"status,omitempty"`
}

// AgentRuntimePoolList is a list of pools.
// +kubebuilder:object:root=true
type AgentRuntimePoolList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []AgentRuntimePool `json:"items"`
}
