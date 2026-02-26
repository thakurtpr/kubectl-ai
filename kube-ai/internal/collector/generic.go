package collector

import (
	"context"
	"fmt"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/yaml"
)

// GenericCollector handles any resource type via the dynamic client.
type GenericCollector struct {
	typedClient   kubernetes.Interface
	dynamicClient dynamic.Interface
	gvr           schema.GroupVersionResource
}

// NewGenericCollector creates a GenericCollector for the given GVR.
func NewGenericCollector(typedClient kubernetes.Interface, dynamicClient dynamic.Interface, gvr schema.GroupVersionResource) *GenericCollector {
	return &GenericCollector{
		typedClient:   typedClient,
		dynamicClient: dynamicClient,
		gvr:           gvr,
	}
}

// Collect fetches the resource via the dynamic client and returns its YAML as RawDescribe.
func (c *GenericCollector) Collect(ctx context.Context, namespace, name string) (*ResourceSnapshot, error) {
	var obj interface{}
	var err error

	if namespace != "" {
		obj, err = c.dynamicClient.Resource(c.gvr).Namespace(namespace).Get(ctx, name, metav1.GetOptions{})
	} else {
		obj, err = c.dynamicClient.Resource(c.gvr).Get(ctx, name, metav1.GetOptions{})
	}
	if err != nil {
		return nil, fmt.Errorf("getting %s %s/%s: %w", c.gvr.Resource, namespace, name, err)
	}

	rawYAML, err := yaml.Marshal(obj)
	if err != nil {
		rawYAML = []byte(fmt.Sprintf("[error marshaling to YAML: %v]", err))
	}

	kind := c.gvr.Resource
	snap := &ResourceSnapshot{
		Kind:        kind,
		Name:        name,
		Namespace:   namespace,
		RawDescribe: string(rawYAML),
		Metadata:    make(map[string]string),
		Logs:        make(map[string]string),
	}

	// Fetch events for this object
	fieldSelector := fmt.Sprintf("involvedObject.name=%s", name)
	if namespace != "" {
		events, err := c.typedClient.CoreV1().Events(namespace).List(ctx, metav1.ListOptions{
			FieldSelector: fieldSelector,
		})
		if err == nil {
			snap.Events = convertAndSortEvents(events.Items, 20)
		}
	}

	return snap, nil
}
