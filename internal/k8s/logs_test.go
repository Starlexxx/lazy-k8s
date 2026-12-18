package k8s

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
)

func TestStreamPodLogsFinalFragment(t *testing.T) {
	const body = "first\n\nlast"

	for _, tt := range []struct {
		name    string
		wantErr error
	}{
		{"EOF", nil},
		{"truncated response", io.ErrUnexpectedEOF},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					if tt.wantErr != nil {
						w.Header().Set("Content-Length", strconv.Itoa(len(body)+1))
					}

					_, _ = io.WriteString(w, body)
				}),
			)
			defer server.Close()

			client := NewTestClient(kubernetes.NewForConfigOrDie(&rest.Config{Host: server.URL}))

			lines, err := client.StreamPodLogs(
				t.Context(),
				"default",
				"web",
				LogOptions{Follow: true},
			)
			if err != nil {
				t.Fatal(err)
			}

			for _, want := range []string{"first\n", "\n", "last"} {
				line, ok := <-lines
				if !ok || line.Error != nil || line.Content != want {
					t.Fatalf("expected %q, got %+v (open: %t)", want, line, ok)
				}
			}

			if tt.wantErr != nil {
				line, ok := <-lines
				if !ok || !errors.Is(line.Error, tt.wantErr) || line.Content != "" {
					t.Fatalf(
						"expected %v after final fragment, got %+v (open: %t)",
						tt.wantErr,
						line,
						ok,
					)
				}
			}

			if line, ok := <-lines; ok {
				t.Fatalf("expected end of stream, got %+v", line)
			}
		})
	}
}

func TestStreamWorkloadLogsEmpty(t *testing.T) {
	client := createTestClient(fake.NewSimpleClientset())

	events, total, err := client.StreamWorkloadLogs(t.Context(), "default", "app=web", LogOptions{})
	if err != nil {
		t.Fatal(err)
	}

	if event, ok := <-events; ok || total != 0 {
		t.Fatalf("expected no pods or events, got total=%d, event=%+v", total, event)
	}
}

func TestStreamWorkloadLogsIdentifiesPods(t *testing.T) {
	pod := func(name string) *corev1.Pod {
		return &corev1.Pod{ObjectMeta: metav1.ObjectMeta{
			Name: name, Namespace: "default", Labels: map[string]string{"app": "web"},
		}}
	}
	client := createTestClient(fake.NewSimpleClientset(pod("pod-a"), pod("pod-b")))

	events, total, err := client.StreamWorkloadLogs(
		t.Context(),
		"default",
		"app=web",
		LogOptions{Follow: true},
	)
	if err != nil {
		t.Fatal(err)
	}

	got := make(map[string]string)

	for event := range events {
		if event.Error != nil {
			t.Fatal(event.Error)
		}

		got[event.Pod] += event.Content
	}

	if total != 2 || len(got) != 2 || got["pod-a"] != "fake logs" || got["pod-b"] != "fake logs" {
		t.Errorf("unexpected log sources: total=%d, logs=%v", total, got)
	}
}

func TestStreamWorkloadLogsRejectsUnsafeSelectors(t *testing.T) {
	clientset := fake.NewSimpleClientset()
	client := createTestClient(clientset)

	for _, selector := range []string{"", "  ", "<none>", "app in ("} {
		_, _, err := client.StreamWorkloadLogs(t.Context(), "default", selector, LogOptions{})
		if err == nil {
			t.Errorf("accepted selector %q", selector)
		}
	}

	if actions := clientset.Actions(); len(actions) != 0 {
		t.Fatalf("unexpected requests for invalid selectors: %v", actions)
	}
}

func TestStreamWorkloadLogsCancelWithFullBuffer(t *testing.T) {
	// Closing the viewer leaves no consumer. synctest requires all workers
	// to exit without draining the pending events.
	synctest.Test(t, func(t *testing.T) {
		pods := &corev1.PodList{Items: make([]corev1.Pod, logStreamBufferSize+1)}
		for i := range pods.Items {
			pods.Items[i].Name = "web-" + strconv.Itoa(i)
			pods.Items[i].Namespace = "default"
			pods.Items[i].Labels = map[string]string{"app": "web"}
		}

		client := createTestClient(fake.NewSimpleClientset(pods))

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		opts := LogOptions{Follow: true}

		events, _, err := client.StreamWorkloadLogs(ctx, "default", "app=web", opts)
		if err != nil {
			t.Fatal(err)
		}

		synctest.Wait()

		if len(events) != cap(events) {
			t.Fatal("expected a full event buffer before cancellation")
		}
	})
}

func TestStreamWorkloadLogsLimitAndCancellation(t *testing.T) {
	const (
		limit    = 5
		podsPath = "/api/v1/namespaces/default/pods"
	)

	var active atomic.Int32

	release := make(chan struct{}, 1)
	mux := http.NewServeMux()
	mux.HandleFunc(podsPath, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[
			{"metadata":{"name":"a"}},{"metadata":{"name":"b"}},{"metadata":{"name":"c"}},
			{"metadata":{"name":"d"}},{"metadata":{"name":"e"}},
			{"metadata":{"name":"next"}},{"metadata":{"name":"last"}}
		]}`)
	})
	mux.HandleFunc(podsPath+"/{pod}/log", func(w http.ResponseWriter, r *http.Request) {
		if n := active.Add(1); n > limit {
			t.Errorf("%d concurrent streams, want at most %d", n, limit)
		}

		defer active.Add(-1)

		if r.PathValue("pod") == "last" {
			t.Error("last pod should remain queued until cancellation")
		}

		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Error(err)

			return
		}

		select {
		case <-release:
		case <-r.Context().Done():
		}
	})

	server := httptest.NewServer(mux)
	defer server.Close()
	defer server.CloseClientConnections()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	client := NewTestClient(kubernetes.NewForConfigOrDie(&rest.Config{Host: server.URL}))

	events, total, err := client.StreamWorkloadLogs(
		ctx,
		"default",
		"app=web",
		LogOptions{Follow: true},
	)
	if err != nil || total != limit+2 {
		t.Fatalf("expected seven matching pods, got total=%d, err=%v", total, err)
	}

	deadline := time.After(5 * time.Second)
	next := func(delta int) string {
		t.Helper()

		select {
		case event, ok := <-events:
			if !ok || event.ConnectedDelta != delta {
				t.Fatalf("expected connection change %d, got %+v (open: %t)", delta, event, ok)
			}

			return event.Pod
		case <-deadline:
			t.Fatalf("timed out waiting for connection change %d", delta)

			return ""
		}
	}

	for range limit {
		next(1)
	}

	release <- struct{}{}

	next(-1)

	if pod := next(1); pod != "next" {
		t.Fatalf("expected next queued pod, got %q", pod)
	}

	cancel()

	for {
		select {
		case _, ok := <-events:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("canceled streams did not close")
		}
	}
}
