package ui

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/tools/clientcmd/api"

	"github.com/Starlexxx/lazy-k8s/internal/k8s"
)

func newSessionModel(t *testing.T, serverA, serverB, namespace string) (*Model, string) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "selected config")
	t.Setenv("KUBECONFIG", filepath.Join(t.TempDir(), "unused"))

	err := clientcmd.WriteToFile(api.Config{
		CurrentContext: "a",
		Clusters: map[string]*api.Cluster{
			"a": {Server: serverA},
			"b": {Server: serverB},
		},
		Contexts: map[string]*api.Context{
			"a": {Cluster: "a", Namespace: "alpha"},
			"b": {Cluster: "b", Namespace: "beta"},
			"x": {Cluster: "missing"},
		},
	}, path)
	if err != nil {
		t.Fatal(err)
	}

	client, err := k8s.NewClient(path, "")
	if err != nil {
		t.Fatal(err)
	}

	cfg := getTestConfig()
	cfg.Namespace = namespace
	cfg.Defaults.Namespace = ""
	cfg.Panels.Visible = []string{"pods"}
	m := NewModel(client, cfg)
	m.Update(wideTestWindow())

	return m, path
}

func switchToContext(m *Model, name rune) tea.Cmd {
	m.Update(runeKey('K'))
	m.Update(runeKey('/'))
	m.Update(runeKey(name))
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})

	return cmd
}

func readResults(t *testing.T, cmd tea.Cmd) []tea.Msg {
	t.Helper()

	if cmd == nil {
		t.Fatal("expected a read command")
	}

	msg := cmd()

	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		return []tea.Msg{msg}
	}

	var results []tea.Msg
	for _, read := range batch {
		results = append(results, readResults(t, read)...)
	}

	return results
}

func requireView(t *testing.T, m *Model, expected ...string) {
	t.Helper()

	view := m.View()
	for _, want := range expected {
		if !strings.Contains(view, want) {
			t.Fatalf("view missing %q:\n%s", want, view)
		}
	}
}

func podServer(t *testing.T, name, cpu string) string {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		switch r.URL.Path {
		case "/api/v1/pods":
			fmt.Fprintf(w, `{"items":[
				{"metadata":{"namespace":"apps","name":"shared"},"spec":{"containers":[{"name":"main"}]}},
				{"metadata":{"namespace":"apps","name":%q}}
			]}`, name)
		case "/apis/metrics.k8s.io/v1beta1/pods":
			fmt.Fprintf(w, `{"items":[{"metadata":{"namespace":"apps","name":"shared"},
				"containers":[{"name":"main","usage":{"cpu":%q,"memory":"64Mi"}}]}]}`, cpu)
		case "/apis/metrics.k8s.io/v1beta1/nodes":
			_, _ = io.WriteString(w, `{"items":[]}`)
		default:
			t.Errorf("unexpected request to %s: %s", name, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	return server.URL
}

func TestContextSwitchDiscardsQueuedPodAndMetricsResults(t *testing.T) {
	m, _ := newSessionModel(t, podServer(t, "old-pod", "111m"), podServer(t, "new-pod", "222m"), "")
	requireView(t, m, "Context: a", "Namespace: alpha")

	m.Update(runeKey('z'))
	_, load := m.Update(runeKey('A'))
	queued := readResults(t, load)

	if cmd := switchToContext(m, 'x'); cmd != nil {
		t.Fatal("failed switch should not reload panels")
	}

	requireView(t, m, "Failed to switch context", "Context: a", "All namespaces")

	for _, msg := range queued {
		m.Update(msg)
	}

	requireView(t, m, "old-pod", "111m")

	_, execRequest := m.Update(runeKey('x'))
	oldExec := execRequest()
	next := switchToContext(m, 'b')
	requireView(t, m, "Context: b", "All namespaces")

	if view := m.View(); strings.Contains(view, "old-pod") || strings.Contains(view, "111m") {
		t.Fatalf("previous data still visible before the new list arrived:\n%s", view)
	}

	for _, msg := range readResults(t, next) {
		m.Update(msg)
	}

	requireView(t, m, "new-pod", "222m")

	for _, msg := range append(queued, oldExec) {
		if _, cmd := m.Update(msg); cmd != nil {
			t.Fatal("a queued action from the previous context was accepted")
		}
	}

	requireView(t, m, "new-pod", "222m")

	m.Update(runeKey('A'))
	requireView(t, m, "Namespace: beta")
}

func TestAllNamespacesHeaderFitsTerminal(t *testing.T) {
	m := NewModel(k8s.NewTestClient(fake.NewSimpleClientset()), getTestConfig())
	m.Update(runeKey('A'))

	for _, size := range []tea.WindowSizeMsg{
		{Width: compactTerminalWidth, Height: compactTerminalHeight},
		wideTestWindow(),
	} {
		m.Update(size)
		requireView(t, m, "All namespaces")

		if rows := lipgloss.Height(m.View()); rows > size.Height {
			t.Errorf("%d rows in a %d-row terminal would hide the header", rows, size.Height)
		}
	}
}

func TestContextSwitchCancelsInFlightList(t *testing.T) {
	started := make(chan struct{})
	canceled := make(chan struct{})

	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		close(canceled)
	}))
	defer server.Close()
	defer server.CloseClientConnections()

	m, _ := newSessionModel(t, server.URL, server.URL, "override")
	requireView(t, m, "Namespace: override")

	_, refresh := m.Update(tea.KeyMsg{Type: tea.KeyCtrlR})

	result := make(chan tea.Msg, 1)

	go func() { result <- refresh() }()

	timeout := time.After(5 * time.Second)
	select {
	case <-started:
	case <-timeout:
		t.Fatal("list did not start")
	}

	switchToContext(m, 'b')

	select {
	case <-canceled:
	case <-timeout:
		t.Fatal("old request was not canceled")
	}

	select {
	case msg := <-result:
		m.Update(msg)
	case <-timeout:
		t.Fatal("canceled command did not return")
	}

	requireView(t, m, "Context: b", "Namespace: override", "Switched to context: b")
}

func TestNamespaceSelectionExitsAllNamespaces(t *testing.T) {
	for _, via := range []string{"picker", "panel"} {
		t.Run(via, func(t *testing.T) {
			client := k8s.NewTestClient(fake.NewSimpleClientset(
				&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "apps"}},
				&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "default"}},
				&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "local", Namespace: "default"}},
				&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "remote", Namespace: "apps"}},
			))
			cfg := getTestConfig()
			cfg.Panels.Visible = []string{"namespaces", "pods"}
			m := NewModel(client, cfg)
			m.Update(wideTestWindow())
			_, refresh := m.Update(tea.KeyMsg{Type: tea.KeyCtrlR})
			previous := readResults(t, refresh)

			_, all := m.Update(runeKey('A'))
			queued := readResults(t, all)

			for _, msg := range append(queued, previous...) {
				m.Update(msg)
			}

			requireView(t, m, "All namespaces", "local", "remote")

			if via == "picker" {
				m.Update(runeKey('n'))
				m.Update(tea.KeyMsg{Type: tea.KeyUp})
			}

			_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			if via == "panel" {
				_, cmd = m.Update(cmd())
			}

			for _, msg := range append(readResults(t, cmd), queued...) {
				m.Update(msg)
			}

			requireView(t, m, "Namespace: apps", "remote")

			view := m.View()
			if strings.Contains(view, "All namespaces") || strings.Contains(view, "local") {
				t.Fatalf("scope was not restricted to apps:\n%s", view)
			}
		})
	}
}

type processModel struct {
	*Model
	cmd    tea.Cmd
	status string
}

func (m processModel) Init() tea.Cmd { return m.cmd }

func (m processModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	_, cmd := m.Model.Update(msg)

	view := m.View()
	if strings.Contains(view, m.status) || strings.Contains(view, "Error:") {
		return m, tea.Quit
	}

	return m, cmd
}

func TestKubectlUsesSelectedContextAndObjectNamespace(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the test commands require /bin/sh")
	}

	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PATH", dir)
	t.Setenv("EDITOR", "editor")

	for name, script := range map[string]string{
		"editor":  "#!/bin/sh\nprintf '\\n' >> \"$1\"\n",
		"kubectl": "#!/bin/sh\nprintf '%s\\n' \"$@\" > args\n",
	} {
		if err := os.WriteFile(name, []byte(script), 0o700); err != nil { //nolint:gosec
			t.Fatal(err)
		}
	}

	server := podServer(t, "other", "111m")
	m, path := newSessionModel(t, server, server, "")
	switchToContext(m, 'b')
	_, all := m.Update(runeKey('A'))

	for _, msg := range readResults(t, all) {
		m.Update(msg)
	}

	for _, tc := range []struct {
		key    rune
		args   []string
		status string
	}{
		{'x', []string{"exec", "-it", "shared", "-c", "main", "--", "/bin/sh"}, "Exited shell in shared/main"},
		{'e', []string{"apply", "-f"}, "Applied changes to shared"},
	} {
		_, cmd := m.Update(runeKey(tc.key))
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		program := tea.NewProgram(processModel{m, cmd, tc.status}, tea.WithContext(ctx),
			tea.WithInput(strings.NewReader("")), tea.WithOutput(io.Discard),
			tea.WithoutRenderer(), tea.WithoutSignalHandler())
		_, err := program.Run()

		cancel()

		if err != nil {
			t.Fatal(err)
		}

		requireView(t, m, tc.status)

		data, err := os.ReadFile("args")
		if err != nil {
			t.Fatal(err)
		}

		got := strings.Split(strings.TrimSpace(string(data)), "\n")

		want := append([]string{"--kubeconfig", path, "--context", "b", "-n", "apps"}, tc.args...)
		if len(got) <= len(want) || !slices.Equal(got[:len(want)], want) {
			t.Fatalf("%c: kubectl args %q, want prefix %q", tc.key, got, want)
		}
	}
}
