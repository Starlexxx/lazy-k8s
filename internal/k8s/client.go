package k8s

import (
	"fmt"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/tools/clientcmd/api"
)

type Client struct {
	clientset   kubernetes.Interface
	kubeconfig  string
	restConfig  *rest.Config
	rawConfig   api.Config
	contextName string
	namespace   string
}

func NewClient(kubeconfig, contextName string) (*Client, error) {
	loadingRules := clientcmd.NewDefaultClientConfigLoadingRules()
	if kubeconfig != "" {
		loadingRules.ExplicitPath = kubeconfig
	}

	configOverrides := &clientcmd.ConfigOverrides{}
	if contextName != "" {
		configOverrides.CurrentContext = contextName
	}

	config := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(
		loadingRules,
		configOverrides,
	)

	rawConfig, err := config.RawConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to get raw config: %w", err)
	}

	restConfig, err := config.ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to get rest config: %w", err)
	}

	clientset, err := kubernetes.NewForConfig(restConfig)
	if err != nil {
		return nil, fmt.Errorf("failed to create clientset: %w", err)
	}

	namespace, _, err := config.Namespace()
	if err != nil {
		return nil, fmt.Errorf("failed to get namespace: %w", err)
	}

	currentContext := rawConfig.CurrentContext
	if contextName != "" {
		currentContext = contextName
	}

	return &Client{
		clientset:   clientset,
		kubeconfig:  kubeconfig,
		restConfig:  restConfig,
		rawConfig:   rawConfig,
		contextName: currentContext,
		namespace:   namespace,
	}, nil
}

// ns falls back to the client's default namespace when none is given.
func (c *Client) ns(namespace string) string {
	if namespace == "" {
		return c.namespace
	}

	return namespace
}

func (c *Client) SetNamespace(ns string) {
	c.namespace = ns
}

func (c *Client) CurrentNamespace() string {
	return c.namespace
}

func (c *Client) CurrentContext() string {
	return c.contextName
}

// Kubeconfig is empty when client-go uses its default loading rules.
func (c *Client) Kubeconfig() string {
	return c.kubeconfig
}

func (c *Client) Clientset() kubernetes.Interface {
	return c.clientset
}

func (c *Client) GetContexts() []string {
	contexts := make([]string, 0, len(c.rawConfig.Contexts))
	for name := range c.rawConfig.Contexts {
		contexts = append(contexts, name)
	}

	return contexts
}

func (c *Client) SwitchContext(contextName string) error {
	next, err := NewClient(c.kubeconfig, contextName)
	if err != nil {
		return err
	}

	*c = *next

	return nil
}

// NewTestClient creates a Client with a fake clientset for use in tests
// outside the k8s package where unexported fields are inaccessible.
func NewTestClient(clientset kubernetes.Interface) *Client {
	return &Client{
		clientset: clientset,
		namespace: "default",
	}
}
