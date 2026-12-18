package ui

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func newPodLogModel(t *testing.T, logs http.HandlerFunc) *Model {
	t.Helper()

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/namespaces/apps/pods", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[{"metadata":{"namespace":"apps","name":"web"},
			"spec":{"containers":[{"name":"main"}]}}]}`)
	})
	mux.HandleFunc("/api/v1/namespaces/apps/pods/web/log", logs)

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	t.Cleanup(server.CloseClientConnections)

	m, _ := newSessionModel(t, server.URL, server.URL, "apps")
	m.Update(tea.WindowSizeMsg{Width: compactTerminalWidth, Height: compactTerminalHeight})
	refresh := requireCmd(t, m, tea.KeyMsg{Type: tea.KeyCtrlR})
	m.Update(refresh())
	requireView(t, m, "web")

	return m
}

func readLogMsg(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()

	result := make(chan tea.Msg, 1)

	go func() { result <- cmd() }()

	select {
	case msg := <-result:
		return msg
	case <-time.After(5 * time.Second):
		t.Fatal("log command did not return")

		return nil
	}
}

func TestPodLogStreamBeforeEOF(t *testing.T) {
	var requests atomic.Int32

	second := make(chan struct{})
	finish := make(chan struct{})
	m := newPodLogModel(t, func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) != 1 {
			t.Error("unexpected second log request")
			http.Error(w, "duplicate", http.StatusBadRequest)

			return
		}

		query := r.URL.Query()
		if query.Get("follow") != "true" || query.Get("tailLines") != "7" {
			t.Errorf("unexpected stream options: %v", query)
		}

		for _, chunk := range []struct {
			line   string
			resume <-chan struct{}
		}{
			{"first-entry", second},
			{"second-entry", finish},
		} {
			fmt.Fprintln(w, chunk.line)

			if err := http.NewResponseController(w).Flush(); err != nil {
				t.Error(err)

				return
			}

			select {
			case <-chunk.resume:
			case <-r.Context().Done():
				return
			}
		}

		_, _ = io.WriteString(w, "last-fragment")
	})
	m.config.Defaults.LogLines = 7
	m.config.Defaults.FollowLogs = false

	open := requireCmd(t, m, runeKey('l'))
	read := requireCmd(t, m, readLogMsg(t, open))
	requireView(t, m, "Logs: web", "[PAUSED]", "first-entry", "Lines: 1")

	close(second)

	read = requireCmd(t, m, readLogMsg(t, read))
	requireView(t, m, "[PAUSED]", "first-entry", "second-entry", "Lines: 2")

	if _, cmd := m.Update(runeKey('f')); cmd != nil {
		t.Fatal("resuming scrolling should not start another command")
	}

	requireView(t, m, "[FOLLOW]")

	close(finish)

	for read != nil {
		_, read = m.Update(readLogMsg(t, read))
	}

	requireView(t, m, "[EOF]", "Lines: 3")

	view := m.View()
	for _, line := range []string{"first-entry", "second-entry", "last-fragment"} {
		if strings.Count(view, line) != 1 {
			t.Fatalf("expected exactly one %q:\n%s", line, view)
		}
	}

	if requests.Load() != 1 || lipgloss.Height(view) > compactTerminalHeight {
		t.Fatalf("requests = %d, rows = %d:\n%s", requests.Load(), lipgloss.Height(view), view)
	}
}

func TestPodLogStreamEscAndReopen(t *testing.T) {
	var requests atomic.Int32

	closed := make(chan struct{})
	m := newPodLogModel(t, func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			fmt.Fprintln(w, "stale-entry")

			if err := http.NewResponseController(w).Flush(); err != nil {
				t.Error(err)

				return
			}

			<-r.Context().Done()
			close(closed)

			return
		}

		fmt.Fprintln(w, "fresh-entry")
	})

	open := requireCmd(t, m, runeKey('l'))
	late := readLogMsg(t, open)

	m.Update(runeKey('f'))
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})

	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("Esc did not close the log request")
	}

	read := requireCmd(t, m, runeKey('l'))
	if _, cmd := m.Update(late); cmd != nil {
		t.Fatal("a batch from a closed stream scheduled another read")
	}

	requireView(t, m, "[FOLLOW]", "Lines: 0")

	for read != nil {
		_, read = m.Update(readLogMsg(t, read))
	}

	requireView(t, m, "fresh-entry", "[EOF]", "Lines: 1")

	if requests.Load() != 2 || strings.Contains(m.View(), "stale-entry") {
		t.Fatalf("unexpected result on reopen:\n%s", m.View())
	}
}

func TestPodLogStreamRequestFailure(t *testing.T) {
	m := newPodLogModel(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"kind":"Status","apiVersion":"v1","status":"Failure",
			"message":"access denied","reason":"Forbidden","code":403}`)
	})

	open := requireCmd(t, m, runeKey('l'))
	if _, read := m.Update(readLogMsg(t, open)); read != nil {
		t.Fatal("failed stream should not retry automatically")
	}

	requireView(t, m, "[ERROR]", "access denied", "Lines: 0")
}
