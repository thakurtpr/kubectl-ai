package collector

import (
	"context"
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/kubernetes"
)

// ServiceCollector collects state for a Kubernetes Service.
type ServiceCollector struct {
	client kubernetes.Interface
}

// NewServiceCollector creates a ServiceCollector.
func NewServiceCollector(client kubernetes.Interface) *ServiceCollector {
	return &ServiceCollector{client: client}
}

// Collect gathers service endpoints, selectors, and related pods.
func (c *ServiceCollector) Collect(ctx context.Context, namespace, name string) (*ResourceSnapshot, error) {
	svc, err := c.client.CoreV1().Services(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("getting service %s/%s: %w", namespace, name, err)
	}

	snap := &ResourceSnapshot{
		Kind:      "Service",
		Name:      name,
		Namespace: namespace,
		Metadata:  make(map[string]string),
		Logs:      make(map[string]string),
	}

	snap.Metadata["Type"] = string(svc.Spec.Type)
	snap.Metadata["ClusterIP"] = svc.Spec.ClusterIP

	if svc.Spec.Type == corev1.ServiceTypeLoadBalancer {
		for _, ing := range svc.Status.LoadBalancer.Ingress {
			if ing.IP != "" {
				snap.Metadata["ExternalIP"] = ing.IP
			}
			if ing.Hostname != "" {
				snap.Metadata["ExternalHostname"] = ing.Hostname
			}
		}
	}

	// Port mappings
	var ports []string
	for _, p := range svc.Spec.Ports {
		port := fmt.Sprintf("%s:%d→%s", p.Protocol, p.Port, p.TargetPort.String())
		if p.NodePort != 0 {
			port += fmt.Sprintf("(NodePort:%d)", p.NodePort)
		}
		ports = append(ports, port)
	}
	snap.Metadata["Ports"] = strings.Join(ports, ", ")

	// Selector
	var selectorParts []string
	for k, v := range svc.Spec.Selector {
		selectorParts = append(selectorParts, fmt.Sprintf("%s=%s", k, v))
	}
	snap.Metadata["Selector"] = strings.Join(selectorParts, ", ")

	// Endpoints
	endpoints, err := c.client.CoreV1().Endpoints(namespace).Get(ctx, name, metav1.GetOptions{})
	if err == nil {
		var addrList []string
		for _, subset := range endpoints.Subsets {
			for _, addr := range subset.Addresses {
				for _, port := range subset.Ports {
					addrList = append(addrList, fmt.Sprintf("%s:%d", addr.IP, port.Port))
				}
			}
		}
		if len(addrList) == 0 {
			snap.Metadata["Endpoints"] = "NONE (no ready endpoints)"
		} else {
			snap.Metadata["Endpoints"] = strings.Join(addrList, ", ")
		}
		snap.Metadata["EndpointCount"] = fmt.Sprintf("%d", len(addrList))
	} else {
		snap.Metadata["Endpoints"] = fmt.Sprintf("[error: %v]", err)
	}

	// Check if selector matches any pods
	if len(svc.Spec.Selector) > 0 {
		sel := labels.SelectorFromSet(svc.Spec.Selector)
		pods, err := c.client.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{
			LabelSelector: sel.String(),
		})
		if err == nil {
			snap.Metadata["MatchingPods"] = fmt.Sprintf("%d", len(pods.Items))
			for _, pod := range pods.Items {
				snap.Related = append(snap.Related, RelatedResource{
					Kind: "Pod",
					Name: pod.Name,
					Note: "selected by this service",
				})
			}
		}
	} else {
		snap.Metadata["MatchingPods"] = "0 (no selector — headless or external)"
	}

	// Events
	events, err := c.client.CoreV1().Events(namespace).List(ctx, metav1.ListOptions{
		FieldSelector: fmt.Sprintf("involvedObject.name=%s,involvedObject.kind=Service", name),
	})
	if err == nil {
		snap.Events = convertAndSortEvents(events.Items, 20)
	}

	snap.RawDescribe = buildServiceDescribe(svc)

	return snap, nil
}

func buildServiceDescribe(svc *corev1.Service) string {
	var b strings.Builder

	fmt.Fprintf(&b, "Name:              %s\n", svc.Name)
	fmt.Fprintf(&b, "Namespace:         %s\n", svc.Namespace)
	fmt.Fprintf(&b, "Type:              %s\n", svc.Spec.Type)
	fmt.Fprintf(&b, "IP:                %s\n", svc.Spec.ClusterIP)

	b.WriteString("\nSelector:\n")
	for k, v := range svc.Spec.Selector {
		fmt.Fprintf(&b, "  %s=%s\n", k, v)
	}

	b.WriteString("\nPort(s):\n")
	for _, p := range svc.Spec.Ports {
		fmt.Fprintf(&b, "  %s %d/%s -> %s\n", p.Name, p.Port, p.Protocol, p.TargetPort.String())
	}

	return b.String()
}
