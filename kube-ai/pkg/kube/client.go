// Package kube provides a Kubernetes client factory with kubeconfig resolution.
package kube

import (
	"fmt"
	"os"
	"path/filepath"

	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	metricsclientset "k8s.io/metrics/pkg/client/clientset/versioned"
)

// KubeClients holds all Kubernetes client types used by kube-ai.
type KubeClients struct {
	// Typed is the standard Kubernetes typed client.
	Typed kubernetes.Interface
	// Dynamic is the dynamic client for unstructured resource access.
	Dynamic dynamic.Interface
	// Metrics is the metrics-server client. May be nil if metrics-server is unavailable.
	Metrics metricsclientset.Interface
	// Namespace is the default namespace from the kubeconfig context.
	Namespace string
}

// NewKubeClients builds KubeClients from the given kubeconfig path.
// Resolution order: kubeconfigFlag → KUBECONFIG env → ~/.kube/config → in-cluster config.
func NewKubeClients(kubeconfigFlag string) (*KubeClients, error) {
	restConfig, namespace, err := buildRESTConfig(kubeconfigFlag)
	if err != nil {
		return nil, fmt.Errorf("building kubeconfig: %w", err)
	}

	typedClient, err := kubernetes.NewForConfig(restConfig)
	if err != nil {
		return nil, fmt.Errorf("creating typed client: %w", err)
	}

	dynamicClient, err := dynamic.NewForConfig(restConfig)
	if err != nil {
		return nil, fmt.Errorf("creating dynamic client: %w", err)
	}

	clients := &KubeClients{
		Typed:     typedClient,
		Dynamic:   dynamicClient,
		Namespace: namespace,
	}

	// Metrics-server is optional — degrade gracefully if unavailable.
	metricsClient, err := metricsclientset.NewForConfig(restConfig)
	if err == nil {
		clients.Metrics = metricsClient
	}

	return clients, nil
}

// buildRESTConfig resolves a *rest.Config and the default namespace from kubeconfig.
func buildRESTConfig(kubeconfigFlag string) (*rest.Config, string, error) {
	kubeconfig := resolveKubeconfig(kubeconfigFlag)

	if kubeconfig != "" {
		loadingRules := &clientcmd.ClientConfigLoadingRules{ExplicitPath: kubeconfig}
		configOverrides := &clientcmd.ConfigOverrides{}
		clientConfig := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loadingRules, configOverrides)

		restConfig, err := clientConfig.ClientConfig()
		if err != nil {
			return nil, "", fmt.Errorf("loading kubeconfig %s: %w", kubeconfig, err)
		}

		ns, _, err := clientConfig.Namespace()
		if err != nil {
			ns = "default"
		}

		return restConfig, ns, nil
	}

	// Try in-cluster config last.
	restConfig, err := rest.InClusterConfig()
	if err != nil {
		return nil, "", fmt.Errorf("no kubeconfig found and not running in-cluster: %w", err)
	}
	return restConfig, "default", nil
}

// resolveKubeconfig finds the kubeconfig path from flag → env → default file.
func resolveKubeconfig(flagValue string) string {
	if flagValue != "" {
		return flagValue
	}
	if env := os.Getenv("KUBECONFIG"); env != "" {
		return env
	}
	if home, err := os.UserHomeDir(); err == nil {
		defaultPath := filepath.Join(home, ".kube", "config")
		if _, err := os.Stat(defaultPath); err == nil {
			return defaultPath
		}
	}
	return ""
}
