package collector

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"sort"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// PodCollector collects comprehensive state for a single Pod.
type PodCollector struct {
	client      kubernetes.Interface
	maxLogLines int
}

// NewPodCollector creates a PodCollector.
func NewPodCollector(client kubernetes.Interface, maxLogLines int) *PodCollector {
	return &PodCollector{client: client, maxLogLines: maxLogLines}
}

// Collect gathers pod spec, status, events, and logs into a ResourceSnapshot.
func (c *PodCollector) Collect(ctx context.Context, namespace, name string) (*ResourceSnapshot, error) {
	pod, err := c.client.CoreV1().Pods(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("getting pod %s/%s: %w", namespace, name, err)
	}

	snap := &ResourceSnapshot{
		Kind:      "Pod",
		Name:      name,
		Namespace: namespace,
		Metadata:  make(map[string]string),
		Logs:      make(map[string]string),
	}

	// --- Metadata ---
	snap.Metadata["Phase"] = string(pod.Status.Phase)
	snap.Metadata["Node"] = pod.Spec.NodeName
	snap.Metadata["PodIP"] = pod.Status.PodIP

	if pod.Spec.NodeName != "" {
		snap.Related = append(snap.Related, RelatedResource{
			Kind: "Node",
			Name: pod.Spec.NodeName,
			Note: "scheduled on",
		})
	}

	// Container statuses
	totalRestarts := 0
	var statusLines []string
	for _, cs := range pod.Status.ContainerStatuses {
		restarts := int(cs.RestartCount)
		totalRestarts += restarts
		ready := "NotReady"
		if cs.Ready {
			ready = "Ready"
		}
		line := fmt.Sprintf("%s: %s, restarts=%d", cs.Name, ready, restarts)
		if cs.LastTerminationState.Terminated != nil {
			t := cs.LastTerminationState.Terminated
			line += fmt.Sprintf(", lastExit=%s(code=%d)", t.Reason, t.ExitCode)
		}
		statusLines = append(statusLines, line)
	}
	snap.Metadata["ContainerStatuses"] = strings.Join(statusLines, "; ")
	snap.Metadata["TotalRestarts"] = fmt.Sprintf("%d", totalRestarts)

	// Last termination reason (most recent across all containers)
	for _, cs := range pod.Status.ContainerStatuses {
		if cs.LastTerminationState.Terminated != nil {
			snap.Metadata["LastTerminationReason"] = cs.LastTerminationState.Terminated.Reason
			snap.Metadata["LastTerminationExitCode"] = fmt.Sprintf("%d", cs.LastTerminationState.Terminated.ExitCode)
			break
		}
	}

	// Resource requests/limits
	for _, c := range pod.Spec.Containers {
		if req := c.Resources.Requests; req != nil {
			snap.Metadata["CPU_Request_"+c.Name] = req.Cpu().String()
			snap.Metadata["Mem_Request_"+c.Name] = req.Memory().String()
		}
		if lim := c.Resources.Limits; lim != nil {
			snap.Metadata["CPU_Limit_"+c.Name] = lim.Cpu().String()
			snap.Metadata["Mem_Limit_"+c.Name] = lim.Memory().String()
		}
	}

	// PVC mounts
	var pvcs []string
	for _, vol := range pod.Spec.Volumes {
		if vol.PersistentVolumeClaim != nil {
			pvcs = append(pvcs, vol.PersistentVolumeClaim.ClaimName)
		}
	}
	if len(pvcs) > 0 {
		snap.Metadata["PVCs"] = strings.Join(pvcs, ", ")
	}

	// Owning controller
	for _, ref := range pod.OwnerReferences {
		if ref.Controller != nil && *ref.Controller {
			snap.Metadata["OwnerKind"] = ref.Kind
			snap.Metadata["OwnerName"] = ref.Name
			snap.Related = append(snap.Related, RelatedResource{
				Kind: ref.Kind,
				Name: ref.Name,
				Note: "owning controller",
			})
			break
		}
	}

	// --- Events ---
	events, err := c.client.CoreV1().Events(namespace).List(ctx, metav1.ListOptions{
		FieldSelector: fmt.Sprintf("involvedObject.name=%s,involvedObject.kind=Pod", name),
	})
	if err == nil {
		snap.Events = convertAndSortEvents(events.Items, 20)
	}

	// --- RawDescribe ---
	snap.RawDescribe = buildPodDescribe(pod)

	// --- Logs ---
	for _, container := range pod.Spec.Containers {
		logs, err := c.fetchLogs(ctx, namespace, name, container.Name, false, c.maxLogLines)
		if err != nil {
			snap.Logs[container.Name] = fmt.Sprintf("[error fetching logs: %v]", err)
		} else {
			snap.Logs[container.Name] = logs
		}

		// Fetch previous container logs if there were restarts
		for _, cs := range pod.Status.ContainerStatuses {
			if cs.Name == container.Name && cs.RestartCount > 0 {
				prevLogs, err := c.fetchLogs(ctx, namespace, name, container.Name, true, 50)
				if err == nil {
					snap.Logs[container.Name+" (previous)"] = prevLogs
				}
				break
			}
		}
	}

	// Init containers
	for _, container := range pod.Spec.InitContainers {
		logs, err := c.fetchLogs(ctx, namespace, name, container.Name, false, c.maxLogLines/2)
		if err == nil {
			snap.Logs["init:"+container.Name] = logs
		}
	}

	return snap, nil
}

func (c *PodCollector) fetchLogs(ctx context.Context, namespace, podName, containerName string, previous bool, lines int) (string, error) {
	logLines := int64(lines)
	opts := &corev1.PodLogOptions{
		Container: containerName,
		Previous:  previous,
		TailLines: &logLines,
	}

	req := c.client.CoreV1().Pods(namespace).GetLogs(podName, opts)
	stream, err := req.Stream(ctx)
	if err != nil {
		return "", err
	}
	defer stream.Close()

	var buf bytes.Buffer
	if _, err := io.Copy(&buf, stream); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// convertAndSortEvents converts core events to EventEntry, warnings first.
func convertAndSortEvents(items []corev1.Event, max int) []EventEntry {
	sort.Slice(items, func(i, j int) bool {
		// Warnings first
		if items[i].Type != items[j].Type {
			return items[i].Type == "Warning"
		}
		// Then most recent
		ti := items[i].LastTimestamp.Time
		tj := items[j].LastTimestamp.Time
		return ti.After(tj)
	})

	if len(items) > max {
		items = items[:max]
	}

	entries := make([]EventEntry, 0, len(items))
	for _, e := range items {
		age := ""
		if !e.LastTimestamp.IsZero() {
			age = formatAge(e.LastTimestamp.Time)
		}
		entries = append(entries, EventEntry{
			Type:    e.Type,
			Reason:  e.Reason,
			Message: e.Message,
			Count:   int(e.Count),
			Age:     age,
		})
	}
	return entries
}

func buildPodDescribe(pod *corev1.Pod) string {
	var b strings.Builder

	fmt.Fprintf(&b, "Name:         %s\n", pod.Name)
	fmt.Fprintf(&b, "Namespace:    %s\n", pod.Namespace)
	fmt.Fprintf(&b, "Node:         %s\n", pod.Spec.NodeName)
	fmt.Fprintf(&b, "Start Time:   %s\n", pod.Status.StartTime)
	fmt.Fprintf(&b, "Status:       %s\n", pod.Status.Phase)

	b.WriteString("\nContainers:\n")
	for _, cs := range pod.Status.ContainerStatuses {
		fmt.Fprintf(&b, "  %s:\n", cs.Name)
		fmt.Fprintf(&b, "    Ready:         %v\n", cs.Ready)
		fmt.Fprintf(&b, "    Restart Count: %d\n", cs.RestartCount)
		if cs.State.Running != nil {
			fmt.Fprintf(&b, "    State:         Running since %s\n", cs.State.Running.StartedAt)
		} else if cs.State.Waiting != nil {
			fmt.Fprintf(&b, "    State:         Waiting (%s: %s)\n", cs.State.Waiting.Reason, cs.State.Waiting.Message)
		} else if cs.State.Terminated != nil {
			t := cs.State.Terminated
			fmt.Fprintf(&b, "    State:         Terminated (exit %d, reason: %s)\n", t.ExitCode, t.Reason)
		}
		if cs.LastTerminationState.Terminated != nil {
			t := cs.LastTerminationState.Terminated
			fmt.Fprintf(&b, "    Last State:    Terminated (exit %d, reason: %s)\n", t.ExitCode, t.Reason)
		}
	}

	b.WriteString("\nConditions:\n")
	for _, cond := range pod.Status.Conditions {
		fmt.Fprintf(&b, "  %s: %s\n", cond.Type, cond.Status)
	}

	b.WriteString("\nVolumes:\n")
	for _, vol := range pod.Spec.Volumes {
		if vol.PersistentVolumeClaim != nil {
			fmt.Fprintf(&b, "  %s (PVC: %s)\n", vol.Name, vol.PersistentVolumeClaim.ClaimName)
		}
	}

	return b.String()
}
