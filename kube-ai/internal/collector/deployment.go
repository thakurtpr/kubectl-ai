package collector

import (
	"context"
	"fmt"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// DeploymentCollector collects state for a Deployment including pods and HPA.
type DeploymentCollector struct {
	client kubernetes.Interface
}

// NewDeploymentCollector creates a DeploymentCollector.
func NewDeploymentCollector(client kubernetes.Interface) *DeploymentCollector {
	return &DeploymentCollector{client: client}
}

// Collect gathers deployment status, events, pods, and optional HPA.
func (c *DeploymentCollector) Collect(ctx context.Context, namespace, name string) (*ResourceSnapshot, error) {
	deploy, err := c.client.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("getting deployment %s/%s: %w", namespace, name, err)
	}

	snap := &ResourceSnapshot{
		Kind:      "Deployment",
		Name:      name,
		Namespace: namespace,
		Metadata:  make(map[string]string),
		Logs:      make(map[string]string),
	}

	// Replica status
	desired := int32(1)
	if deploy.Spec.Replicas != nil {
		desired = *deploy.Spec.Replicas
	}
	snap.Metadata["DesiredReplicas"] = fmt.Sprintf("%d", desired)
	snap.Metadata["ReadyReplicas"] = fmt.Sprintf("%d", deploy.Status.ReadyReplicas)
	snap.Metadata["AvailableReplicas"] = fmt.Sprintf("%d", deploy.Status.AvailableReplicas)
	snap.Metadata["UpdatedReplicas"] = fmt.Sprintf("%d", deploy.Status.UpdatedReplicas)
	snap.Metadata["ObservedGeneration"] = fmt.Sprintf("%d", deploy.Status.ObservedGeneration)

	// Conditions
	var conditions []string
	for _, cond := range deploy.Status.Conditions {
		conditions = append(conditions, fmt.Sprintf("%s=%s(%s)", cond.Type, cond.Status, cond.Reason))
	}
	snap.Metadata["Conditions"] = strings.Join(conditions, "; ")

	// Strategy
	snap.Metadata["Strategy"] = string(deploy.Spec.Strategy.Type)

	// --- Pods from ReplicaSet ---
	if err := c.collectPods(ctx, snap, deploy); err != nil {
		snap.Metadata["PodCollectionError"] = err.Error()
	}

	// --- HPA ---
	if err := c.collectHPA(ctx, snap, namespace, name); err != nil {
		// HPA is optional
		_ = err
	}

	// --- Events ---
	events, err := c.client.CoreV1().Events(namespace).List(ctx, metav1.ListOptions{
		FieldSelector: fmt.Sprintf("involvedObject.name=%s,involvedObject.kind=Deployment", name),
	})
	if err == nil {
		snap.Events = convertAndSortEvents(events.Items, 20)
	}

	snap.RawDescribe = buildDeploymentDescribe(deploy)

	return snap, nil
}

func (c *DeploymentCollector) collectPods(ctx context.Context, snap *ResourceSnapshot, deploy *appsv1.Deployment) error {
	selector := metav1.FormatLabelSelector(deploy.Spec.Selector)
	pods, err := c.client.CoreV1().Pods(deploy.Namespace).List(ctx, metav1.ListOptions{
		LabelSelector: selector,
		Limit:         5,
	})
	if err != nil {
		return fmt.Errorf("listing pods for deployment: %w", err)
	}

	var podStatuses []string
	for _, pod := range pods.Items {
		phase := string(pod.Status.Phase)
		restarts := int32(0)
		for _, cs := range pod.Status.ContainerStatuses {
			restarts += cs.RestartCount
		}
		podStatuses = append(podStatuses, fmt.Sprintf("%s: %s (restarts=%d)", pod.Name, phase, restarts))

		snap.Related = append(snap.Related, RelatedResource{
			Kind: "Pod",
			Name: pod.Name,
			Note: "managed pod",
		})
	}
	snap.Metadata["SamplePods"] = strings.Join(podStatuses, "; ")

	return nil
}

func (c *DeploymentCollector) collectHPA(ctx context.Context, snap *ResourceSnapshot, namespace, name string) error {
	hpas, err := c.client.AutoscalingV2().HorizontalPodAutoscalers(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return err
	}

	for _, hpa := range hpas.Items {
		if hpa.Spec.ScaleTargetRef.Kind == "Deployment" && hpa.Spec.ScaleTargetRef.Name == name {
			snap.Metadata["HPA"] = fmt.Sprintf("%s (min=%d max=%d current=%d)",
				hpa.Name,
				*hpa.Spec.MinReplicas,
				hpa.Spec.MaxReplicas,
				hpa.Status.CurrentReplicas,
			)

			// HPA metrics
			var metricLines []string
			for _, m := range hpa.Status.CurrentMetrics {
				if m.Type == autoscalingv2.ResourceMetricSourceType && m.Resource != nil {
					metricLines = append(metricLines,
						fmt.Sprintf("%s: current=%v", m.Resource.Name, m.Resource.Current.AverageUtilization),
					)
				}
			}
			if len(metricLines) > 0 {
				snap.Metadata["HPAMetrics"] = strings.Join(metricLines, "; ")
			}

			snap.Related = append(snap.Related, RelatedResource{
				Kind: "HorizontalPodAutoscaler",
				Name: hpa.Name,
				Note: "scales this deployment",
			})
			break
		}
	}

	return nil
}

func buildDeploymentDescribe(d *appsv1.Deployment) string {
	var b strings.Builder

	fmt.Fprintf(&b, "Name:                   %s\n", d.Name)
	fmt.Fprintf(&b, "Namespace:              %s\n", d.Namespace)
	fmt.Fprintf(&b, "Selector:               %s\n", metav1.FormatLabelSelector(d.Spec.Selector))

	desired := int32(1)
	if d.Spec.Replicas != nil {
		desired = *d.Spec.Replicas
	}
	fmt.Fprintf(&b, "Replicas:               %d desired | %d updated | %d ready | %d available\n",
		desired, d.Status.UpdatedReplicas, d.Status.ReadyReplicas, d.Status.AvailableReplicas)
	fmt.Fprintf(&b, "Strategy:               %s\n", d.Spec.Strategy.Type)

	b.WriteString("\nConditions:\n")
	for _, cond := range d.Status.Conditions {
		fmt.Fprintf(&b, "  %-20s %s  %s\n", cond.Type, cond.Status, cond.Message)
	}

	return b.String()
}
