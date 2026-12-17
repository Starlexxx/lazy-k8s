package k8s

import (
	"path/filepath"
	"testing"

	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/tools/clientcmd/api"
)

func TestSwitchContextKeepsKubeconfig(t *testing.T) {
	dir := t.TempDir()
	writeConfig := func(namespace string) string {
		t.Helper()

		cfg := api.Config{
			CurrentContext: "start",
			Clusters:       map[string]*api.Cluster{"local": {Server: "https://127.0.0.1"}},
			Contexts: map[string]*api.Context{
				"start":  {Cluster: "local"},
				"target": {Cluster: "local", Namespace: namespace},
			},
		}

		path := filepath.Join(dir, namespace)
		if err := clientcmd.WriteToFile(cfg, path); err != nil {
			t.Fatal(err)
		}

		return path
	}

	t.Setenv("KUBECONFIG", writeConfig("ambient"))
	t.Setenv("KUBERNETES_SERVICE_HOST", "")

	for _, tt := range []struct {
		path string
		want string
	}{
		{writeConfig("explicit"), "explicit"},
		{"", "ambient"},
	} {
		t.Run(tt.want, func(t *testing.T) {
			client, err := NewClient(tt.path, "")
			if err != nil {
				t.Fatal(err)
			}

			if got := client.CurrentNamespace(); got != "default" {
				t.Fatalf("namespace without a context override = %q, want default", got)
			}

			if err := client.SwitchContext("target"); err != nil {
				t.Fatal(err)
			}

			if client.CurrentContext() != "target" || client.CurrentNamespace() != tt.want ||
				client.Kubeconfig() != tt.path {
				t.Fatalf("unexpected context, namespace or kubeconfig: %q, %q, %q",
					client.CurrentContext(), client.CurrentNamespace(), client.Kubeconfig())
			}

			active := client.Clientset()
			if err := client.SwitchContext("missing"); err == nil {
				t.Fatal("expected an error for a missing context")
			}

			if client.Clientset() != active || client.CurrentContext() != "target" ||
				client.CurrentNamespace() != tt.want || client.Kubeconfig() != tt.path {
				t.Fatal("failed switch changed the active session")
			}
		})
	}
}

func TestClientSetNamespace(t *testing.T) {
	client := &Client{
		namespace: "default",
	}

	client.SetNamespace("my-namespace")

	if client.namespace != "my-namespace" {
		t.Errorf("SetNamespace() namespace = %q, want %q", client.namespace, "my-namespace")
	}

	client.SetNamespace("")

	if client.namespace != "" {
		t.Errorf("SetNamespace() namespace = %q, want empty string", client.namespace)
	}
}

func TestClientCurrentNamespace(t *testing.T) {
	client := &Client{
		namespace: "test-namespace",
	}

	result := client.CurrentNamespace()
	if result != "test-namespace" {
		t.Errorf("CurrentNamespace() = %q, want %q", result, "test-namespace")
	}
}

func TestClientCurrentContext(t *testing.T) {
	client := &Client{
		contextName: "my-context",
	}

	result := client.CurrentContext()
	if result != "my-context" {
		t.Errorf("CurrentContext() = %q, want %q", result, "my-context")
	}
}

func TestClientClientset(t *testing.T) {
	fakeClientset := fake.NewSimpleClientset()
	client := &Client{
		clientset: fakeClientset,
	}

	result := client.Clientset()
	if result == nil {
		t.Error("Clientset() returned nil")
	}
}

func TestClientGetContexts(t *testing.T) {
	client := &Client{
		rawConfig: api.Config{
			Contexts: map[string]*api.Context{
				"context-1": {},
				"context-2": {},
				"context-3": {},
			},
		},
	}

	contexts := client.GetContexts()
	if len(contexts) != 3 {
		t.Errorf("GetContexts() returned %d contexts, want 3", len(contexts))
	}

	// Verify all contexts are present (order may vary)
	contextMap := make(map[string]bool)
	for _, ctx := range contexts {
		contextMap[ctx] = true
	}

	for _, expected := range []string{"context-1", "context-2", "context-3"} {
		if !contextMap[expected] {
			t.Errorf("GetContexts() missing expected context %q", expected)
		}
	}
}

func TestClientGetContextsEmpty(t *testing.T) {
	client := &Client{
		rawConfig: api.Config{
			Contexts: map[string]*api.Context{},
		},
	}

	contexts := client.GetContexts()
	if len(contexts) != 0 {
		t.Errorf("GetContexts() returned %d contexts, want 0", len(contexts))
	}
}
