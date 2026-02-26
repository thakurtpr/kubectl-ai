package collector

import (
	"context"
	"fmt"
	"sort"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	metricsclientset "k8s.io/metrics/pkg/client/clientset/versioned"
)

// NodeCollector collects state for a Kubernetes Node.
type NodeCollector struct {
	client        kubernetes.Interface
	metricsClient metricsclientset.Interface // may be nil
}

// NewNodeCollector creates a NodeCollector. metricsClient may be nil.
func NewNodeCollector(client kubernetes.Interface, metricsClient metricsclientset.Interface) *NodeCollector {
	return &NodeCollector{client: client, metricsClient: metricsClient}
}

// Collect gathers node conditions, capacity, taints, and top pods.
func (c *NodeCollector) Collect(ctx context.Context, namespace, name string) (*ResourceSnapshot, error) {
	node, err := c.client.CoreV1().Nodes().Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("getting node %s: %w", name, err)
	}

	snap := &ResourceSnapshot{
		Kind:      "Node",
		Name:      name,
		Namespace: "", // nodes are cluster-scoped
		Metadata:  make(map[string]string),
		Logs:      make(map[string]string),
	}

	// Conditions
	for _, cond := range node.Status.Conditions {
		snap.Metadata["Condition_"+string(cond.Type)] = string(cond.Status)
	}

	// Allocatable vs capacity
	if cpu, ok := node.Status.Allocatable[corev1.ResourceCPU]; ok {
		snap.Metadata["CPU_Allocatable"] = cpu.String()
	}
	if mem, ok := node.Status.Allocatable[corev1.ResourceMemory]; ok {
		snap.Metadata["Mem_Allocatable"] = mem.String()
	}
	if cpu, ok := node.Status.Capacity[corev1.ResourceCPU]; ok {
		snap.Metadata["CPU_Capacity"] = cpu.String()
	}
	if mem, ok := node.Status.Capacity[corev1.ResourceMemory]; ok {
		snap.Metadata["Mem_Capacity"] = mem.String()
	}
	if pods, ok := node.Status.Allocatable[corev1.ResourcePods]; ok {
		snap.Metadata["Pods_Allocatable"] = pods.String()
	}

	// Taints
	var taints []string
	for _, t := range node.Spec.Taints {
		taints = append(taints, fmt.Sprintf("%s=%s:%s", t.Key, t.Value, t.Effect))
	}
	if len(taints) > 0 {
		snap.Metadata["Taints"] = strings.Join(taints, ", ")
	}

	// Node info
	snap.Metadata["KubeletVersion"] = node.Status.NodeInfo.KubeletVersion
	snap.Metadata["OS"] = node.Status.NodeInfo.OSImage
	snap.Metadata["ContainerRuntime"] = node.Status.NodeInfo.ContainerRuntimeVersion

	// Internal/external IP
	for _, addr := range node.Status.Addresses {
		if addr.Type == corev1.NodeInternalIP {
			snap.Metadata["InternalIP"] = addr.Address
		}
	}

	// Top pods by CPU (metrics-server, optional)
	if c.metricsClient != nil {
		c.collectTopPods(ctx, snap, name)
	}

	// Events
	events, err := c.client.CoreV1().Events("").List(ctx, metav1.ListOptions{
		FieldSelector: fmt.Sprintf("involvedObject.name=%s,involvedObject.kind=Node", name),
	})
	if err == nil {
		snap.Events = convertAndSortEvents(events.Items, 20)
	}

	snap.RawDescribe = buildNodeDescribe(node)

	return snap, nil
}

func (c *NodeCollector) collectTopPods(ctx context.Context, snap *ResourceSnapshot, nodeName string) {
	// List all pod metrics and filter by node
	allPodMetrics, err := c.metricsClient.MetricsV1beta1().PodMetricses("").List(ctx, metav1.ListOptions{})
	if err != nil {
		return
	}

	type podCPU struct {
		name string
		ns   string
		cpu  int64
	}

	var pods []podCPU
	for _, pm := range allPodMetrics.Items {
		// We need to check which node the pod is on
		pod, err := c.client.CoreV1().Pods(pm.Namespace).Get(ctx, pm.Name, metav1.GetOptions{})
		if err != nil || pod.Spec.NodeName != nodeName {
			continue
		}
		totalCPU := int64(0)
		for _, c := range pm.Containers {
			totalCPU += c.Usage.Cpu().MilliValue()
		}
		pods = append(pods, podCPU{name: pm.Name, ns: pm.Namespace, cpu: totalCPU})
	}

	sort.Slice(pods, func(i, j int) bool { return pods[i].cpu > pods[j].cpu })
	if len(pods) > 5 {
		pods = pods[:5]
	}

	var lines []string
	for _, p := range pods {
		lines = append(lines, fmt.Sprintf("%s/%s: %dm CPU", p.ns, p.name, p.cpu))
	}
	if len(lines) > 0 {
		snap.Metadata["TopPodsByCPU"] = strings.Join(lines, "; ")
	}
}

func buildNodeDescribe(node *corev1.Node) string {
	var b strings.Builder

	fmt.Fprintf(&b, "Name:            %s\n", node.Name)

	b.WriteString("\nConditions:\n")
	b.WriteString("  Type               Status  Message\n")
	for _, cond := range node.Status.Conditions {
		fmt.Fprintf(&b, "  %-18s %-7s %s\n", cond.Type, cond.Status, cond.Message)
	}

	b.WriteString("\nCapacity:\n")
	for res, qty := range node.Status.Capacity {
		fmt.Fprintf(&b, "  %-20s %s\n", res, qty.String())
	}

	b.WriteString("\nAllocatable:\n")
	for res, qty := range node.Status.Allocatable {
		fmt.Fprintf(&b, "  %-20s %s\n", res, qty.String())
	}

	if len(node.Spec.Taints) > 0 {
		b.WriteString("\nTaints:\n")
		for _, t := range node.Spec.Taints {
			fmt.Fprintf(&b, "  %s=%s:%s\n", t.Key, t.Value, t.Effect)
		}
	}

	return b.String()
}

