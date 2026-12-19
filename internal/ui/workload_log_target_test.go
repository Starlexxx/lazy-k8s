package ui

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"

	"github.com/Starlexxx/lazy-k8s/internal/k8s"
)

func newWorkloadLogModel(t *testing.T, client kubernetes.Interface, panel string) *Model {
	t.Helper()

	cfg := getTestConfig()
	cfg.Panels.Visible = []string{panel}
	cfg.Defaults.LogLines = 7
	cfg.Defaults.FollowLogs = false

	m := NewModel(k8s.NewTestClient(client), cfg)
	m.Update(tea.WindowSizeMsg{Width: compactTerminalWidth, Height: compactTerminalHeight})
	load := requireCmd(t, m, runeKey('A'))
	m.Update(load())

	return m
}

func TestWorkloadLogsWithoutTarget(t *testing.T) {
	meta := metav1.ObjectMeta{Name: "web", Namespace: "apps"}

	for _, tt := range []struct {
		name, panel string
		objects     []runtime.Object
		want        string
	}{
		{"no selection", "deployments", nil, "Logs not available"},
		{"unsupported", "services", []runtime.Object{&corev1.Service{ObjectMeta: meta}}, "Logs not available"},
		{"nil selector", "deployments", []runtime.Object{&appsv1.Deployment{ObjectMeta: meta}}, "has no pod selector"},
		{"empty selector", "deployments", []runtime.Object{&appsv1.Deployment{
			ObjectMeta: meta,
			Spec:       appsv1.DeploymentSpec{Selector: &metav1.LabelSelector{}},
		}}, "non-empty pod selector"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client := fake.NewSimpleClientset(tt.objects...)
			m := newWorkloadLogModel(t, client, tt.panel)
			client.ClearActions()

			_, cmd := m.Update(runeKey('l'))
			if cmd != nil {
				m.Update(readLogMsg(t, cmd))
			}

			requireView(t, m, tt.want)

			if actions := client.Actions(); len(actions) != 0 {
				t.Fatalf("unexpected requests without a log target: %v", actions)
			}
		})
	}
}

func workloadLogServer(
	t *testing.T,
	group, panel string,
	logs http.HandlerFunc,
) kubernetes.Interface {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("/apis/"+group+"/v1/"+panel, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[{"metadata":{"namespace":"apps","name":"demo"},
			"spec":{"selector":{"matchLabels":{"app":"demo"}}}}]}`)
	})
	mux.HandleFunc("/api/v1/namespaces/apps/pods", func(w http.ResponseWriter, r *http.Request) {
		if selector := r.URL.Query().Get("labelSelector"); selector != "app=demo" {
			t.Errorf("unexpected pod selector: %q", selector)
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(
			w,
			`{"items":[{"metadata":{"name":"fast"}},{"metadata":{"name":"idle"}},
			{"metadata":{"name":"blocked"}},{"metadata":{"name":"denied"}},{"metadata":{"name":"broken"}}]}`,
		)
	})
	mux.HandleFunc("/api/v1/namespaces/apps/pods/{pod}/log", logs)

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	t.Cleanup(server.CloseClientConnections)

	return kubernetes.NewForConfigOrDie(&rest.Config{Host: server.URL})
}

type workloadStreams struct {
	resume  chan struct{}
	blocked chan struct{}
	stopped chan string
}

func (s workloadStreams) handler(t *testing.T) http.HandlerFunc {
	t.Helper()

	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if query.Get("follow") != "true" || query.Get("tailLines") != "7" {
			t.Errorf("unexpected stream options: %v", query)
		}

		name := r.PathValue("pod")
		switch name {
		case "denied":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"kind":"Status","apiVersion":"v1","status":"Failure",
				"message":"access denied","reason":"Forbidden","code":403}`)

			return
		case "broken":
			w.Header().Set("Content-Length", "20")
			_, _ = io.WriteString(w, "partial")

			return
		case "blocked":
			close(s.blocked)
		case "fast", "idle":
			if name == "fast" {
				fmt.Fprintln(w, "first")
			}

			if err := http.NewResponseController(w).Flush(); err != nil {
				t.Error(err)

				return
			}
		default:
			t.Errorf("unexpected pod: %s", name)

			return
		}

		if name == "fast" {
			select {
			case <-s.resume:
				fmt.Fprintln(w, "second")

				if err := http.NewResponseController(w).Flush(); err != nil {
					t.Error(err)
				}
			case <-r.Context().Done():
				return
			}
		}

		<-r.Context().Done()

		s.stopped <- name
	}
}

func TestWorkloadLogStreams(t *testing.T) {
	for _, tt := range []struct {
		kind, panel, group string
	}{
		{"Deployment", "deployments", "apps"},
		{"StatefulSet", "statefulsets", "apps"},
		{"DaemonSet", "daemonsets", "apps"},
		{"Job", "jobs", "batch"},
	} {
		t.Run(tt.kind, func(t *testing.T) {
			streams := workloadStreams{
				resume:  make(chan struct{}),
				blocked: make(chan struct{}),
				stopped: make(chan string, 3),
			}
			client := workloadLogServer(t, tt.group, tt.panel, streams.handler(t))
			m := newWorkloadLogModel(t, client, tt.panel)
			open := requireCmd(t, m, runeKey('l'))
			read := requireCmd(t, m, readLogMsg(t, open))
			requireView(t, m, "Logs: "+tt.kind+"/demo", "0/5 pods", "[PAUSED]")

			for !strings.Contains(m.View(), "Lines: 4") || !strings.Contains(m.View(), "2/5 pods") {
				read = requireCmd(t, m, readLogMsg(t, read))
			}

			requireView(t, m, "[fast] first", "[denied] <error: access denied>",
				"[broken] partial", "[broken] <error: unexpected EOF>", "[PAUSED]")

			select {
			case <-streams.blocked:
			case <-time.After(5 * time.Second):
				t.Fatal("expected a pending log request")
			}

			m.Update(runeKey('f'))
			close(streams.resume)

			for !strings.Contains(m.View(), "[fast] second") || !strings.Contains(m.View(), "2/5 pods") {
				read = requireCmd(t, m, readLogMsg(t, read))
			}

			requireView(t, m, "[FOLLOW]", "Lines: 5", "2/5 pods")

			view := m.View()
			if strings.Index(view, "[fast] first") > strings.Index(view, "[fast] second") ||
				strings.Index(view, "[broken] partial") > strings.Index(view, "[broken] <error:") {
				t.Fatalf("per-pod ordering lost:\n%s", view)
			}

			m.Update(tea.KeyMsg{Type: tea.KeyEsc})

			pending := map[string]bool{"fast": true, "idle": true, "blocked": true}

			for len(pending) > 0 {
				select {
				case name := <-streams.stopped:
					delete(pending, name)
				case <-time.After(5 * time.Second):
					t.Fatalf("Esc did not close requests for %v", pending)
				}
			}
		})
	}
}
