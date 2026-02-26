// Package collector defines interfaces and types for collecting Kubernetes resource state.
package collector

import "context"

// ResourceSnapshot is the complete picture of a single Kubernetes resource,
// assembled by a ResourceCollector and passed to the context builder.
type ResourceSnapshot struct {
	Kind        string
	Name        string
	Namespace   string
	RawDescribe string            // human-readable describe equivalent
	Events      []EventEntry      // sorted: Warning first, then by time descending
	Logs        map[string]string // container name → log content
	Metadata    map[string]string // key facts: restartCount, phase, nodeSelector, etc.
	Related     []RelatedResource // linked resources
}

// EventEntry represents a single Kubernetes event.
type EventEntry struct {
	Type    string // "Warning" | "Normal"
	Reason  string
	Message string
	Count   int
	Age     string
}

// RelatedResource links another Kubernetes object to the snapshot for additional context.
type RelatedResource struct {
	Kind string
	Name string
	Note string // e.g. "owning deployment", "backing service"
}

// ResourceCollector gathers state for a specific resource kind.
type ResourceCollector interface {
	Collect(ctx context.Context, namespace, name string) (*ResourceSnapshot, error)
}
