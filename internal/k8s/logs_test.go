package k8s

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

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

func TestGetPodsLogSnapshotEmpty(t *testing.T) {
	client := createTestClient(fake.NewSimpleClientset())

	got, err := client.GetPodsLogSnapshot(context.Background(), "default", nil, LogOptions{})
	if err != nil {
		t.Fatalf("GetPodsLogSnapshot returned error: %v", err)
	}

	if got != "" {
		t.Errorf("GetPodsLogSnapshot with empty pod list = %q, want empty string", got)
	}
}

func TestGetPodsLogSnapshotPrefixesLines(t *testing.T) {
	// fake clientset returns "fake logs" for every GetLogs call; the test
	// verifies our prefixing wraps that content with the right pod names
	// rather than the content of the logs themselves.
	clientset := fake.NewSimpleClientset(
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "pod-a", Namespace: "default"},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "pod-b", Namespace: "default"},
		},
	)
	client := createTestClient(clientset)

	got, err := client.GetPodsLogSnapshot(
		context.Background(),
		"default",
		[]string{"pod-a", "pod-b"},
		LogOptions{TailLines: 10},
	)
	if err != nil {
		t.Fatalf("GetPodsLogSnapshot returned error: %v", err)
	}

	if !strings.Contains(got, "[pod-a] ") {
		t.Errorf("GetPodsLogSnapshot missing pod-a prefix: %q", got)
	}

	if !strings.Contains(got, "[pod-b] ") {
		t.Errorf("GetPodsLogSnapshot missing pod-b prefix: %q", got)
	}
}
