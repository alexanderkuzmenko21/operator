/*
Copyright 2026.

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

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// EDIT THIS FILE!  THIS IS SCAFFOLDING FOR YOU TO OWN!
// NOTE: json tags are required.  Any new fields you add must have json tags for the fields to be serialized.

// Phase represents the lifecycle state of a ManagedDatabase
type Phase string

const (
	PhaseCreating     Phase = "Creating"     // intent recorded, POST not confirmed yet
	PhaseProvisioning Phase = "Provisioning" // we have an ID, API is working
	PhaseReady        Phase = "Ready"
	PhaseFailed       Phase = "Failed"
	PhaseUnknown      Phase = "Unknown" // create outcome unknown, needs a human
)

// ManagedDatabaseSpec defines the desired state of ManagedDatabase
type ManagedDatabaseSpec struct {
	// Engine is the database engine (e.g. postgres)
	// +kubebuilder:validation:MinLength=1
	Engine string `json:"engine"`

	// SizeGB is the requested storage size in gigabytes. It cannot be changed
	// after creation because the provisioning API has no resize operation.
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="sizeGB is immutable"
	SizeGB int `json:"sizeGB"`
}

// ManagedDatabaseStatus defines the observed state of ManagedDatabase.
type ManagedDatabaseStatus struct {
	// Phase represents the current lifecycle state (Creating, Provisioning, Ready, Failed)
	Phase Phase `json:"phase,omitempty"`

	// DatabaseID is the external identifier returned by the provisioning API
	DatabaseID string `json:"databaseID,omitempty"`

	// Endpoint is the connection string once the database is Ready
	Endpoint string `json:"endpoint,omitempty"`

	// Message provides human-readable details about errors or state changes
	Message string `json:"message,omitempty"`

	// Conditions represent the latest available observations of the database state
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Engine",type=string,JSONPath=`.spec.engine`
// +kubebuilder:printcolumn:name="Size",type=integer,JSONPath=`.spec.sizeGB`
// +kubebuilder:printcolumn:name="State",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Endpoint",type=string,JSONPath=`.status.endpoint`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// ManagedDatabase is the Schema for the manageddatabases API
type ManagedDatabase struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   ManagedDatabaseSpec   `json:"spec,omitempty"`
	Status ManagedDatabaseStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// ManagedDatabaseList contains a list of ManagedDatabase
type ManagedDatabaseList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []ManagedDatabase `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &ManagedDatabase{}, &ManagedDatabaseList{})
		return nil
	})
}
