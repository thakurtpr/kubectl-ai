// Package context assembles Kubernetes resource snapshots into LLM-ready prompt context.
package context

import (
	"fmt"
	"strings"

	"github.com/thakurpr/kube-ai/internal/collector"
)

// Build assembles a ResourceSnapshot into a structured text block for the LLM.
func Build(snap *collector.ResourceSnapshot) string {
	var b strings.Builder

	b.WriteString("=== KUBERNETES RESOURCE CONTEXT ===\n")
	fmt.Fprintf(&b, "Kind:      %s\n", snap.Kind)
	fmt.Fprintf(&b, "Name:      %s\n", snap.Name)
	if snap.Namespace != "" {
		fmt.Fprintf(&b, "Namespace: %s\n", snap.Namespace)
	}
	b.WriteString("\n")

	// --- Metadata ---
	if len(snap.Metadata) > 0 {
		b.WriteString("--- METADATA ---\n")
		for k, v := range snap.Metadata {
			if v != "" {
				fmt.Fprintf(&b, "%-30s %s\n", k+":", v)
			}
		}
		b.WriteString("\n")
	}

	// --- Events ---
	if len(snap.Events) > 0 {
		b.WriteString("--- EVENTS (warnings first) ---\n")
		for _, e := range snap.Events {
			count := ""
			if e.Count > 1 {
				count = fmt.Sprintf("(x%d, %s ago)", e.Count, e.Age)
			} else if e.Age != "" {
				count = fmt.Sprintf("(%s ago)", e.Age)
			}
			fmt.Fprintf(&b, "[%s] %s: %s %s\n", e.Type, e.Reason, e.Message, count)
		}
		b.WriteString("\n")
	}

	// --- Logs ---
	for containerName, logs := range snap.Logs {
		if logs == "" {
			continue
		}
		fmt.Fprintf(&b, "--- LOGS: %s ---\n", containerName)
		b.WriteString(logs)
		if !strings.HasSuffix(logs, "\n") {
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}

	// --- Raw Describe ---
	if snap.RawDescribe != "" {
		b.WriteString("--- RESOURCE DESCRIBE ---\n")
		b.WriteString(snap.RawDescribe)
		b.WriteString("\n")
	}

	// --- Related Resources ---
	if len(snap.Related) > 0 {
		b.WriteString("--- RELATED RESOURCES ---\n")
		for _, r := range snap.Related {
			fmt.Fprintf(&b, "%s: %s (%s)\n", r.Kind, r.Name, r.Note)
		}
		b.WriteString("\n")
	}

	return b.String()
}
