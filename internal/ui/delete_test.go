package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/Starlexxx/lazy-k8s/internal/k8s"
	"github.com/Starlexxx/lazy-k8s/internal/ui/components"
	"github.com/Starlexxx/lazy-k8s/internal/ui/panels"
)

func newDeleteTestModel(objects ...runtime.Object) (*Model, *fake.Clientset) {
	clientset := fake.NewSimpleClientset(objects...)
	client := k8s.NewTestClient(clientset)
	m := createTestModel()
	m.k8sClient = client
	m.panels = []panels.Panel{panels.NewPodsPanel(client, m.styles)}
	m.header = components.NewHeader(m.styles, client.CurrentContext(), client.CurrentNamespace())
	m.statusBar = components.NewStatusBar(m.styles)
	m.confirm = components.NewConfirm(m.styles)

	return m, clientset
}

func runeKey(r rune) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
}

func TestDeleteKeepsConfirmedPodAfterLateRefresh(t *testing.T) {
	m, clientset := newDeleteTestModel(
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "api-1", Namespace: "apps", UID: "api-uid"},
		},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "web-2", Namespace: "default", UID: "web-uid"},
		},
	)
	panel := m.panels[0]
	late := panel.Refresh()()

	_, allNamespaces := m.Update(runeKey('A'))
	m.Update(allNamespaces())

	if !panel.NavigateTo("api-1", "apps") {
		t.Fatal("api-1 not found in All namespaces")
	}

	clientset.ClearActions()
	m.Update(runeKey('D'))
	dialog := m.View()

	for _, want := range []string{"Delete Pod?", "Context:", "apps/api-1", "api-uid"} {
		if !strings.Contains(dialog, want) {
			t.Fatalf("confirmation missing %q:\n%s", want, dialog)
		}
	}

	m.Update(late)

	if panel.SelectedName() != "web-2" || m.View() != dialog {
		t.Fatal("late list must change the selected row but not the confirmation")
	}

	_, cmd := m.Update(runeKey('y'))
	if cmd == nil || len(clientset.Actions()) != 0 || m.historyStore.Len() != 0 {
		t.Fatal("confirmation should queue the delete without recording success")
	}

	_, refresh := m.Update(cmd())

	actions := clientset.Actions()
	if len(actions) != 1 {
		t.Fatalf("expected one delete, got %v", actions)
	}

	action, ok := actions[0].(k8stesting.DeleteAction)
	if !ok || !action.Matches("delete", "pods") ||
		action.GetNamespace() != "apps" || action.GetName() != "api-1" {
		t.Fatalf("wrong delete target: %v", actions[0])
	}

	pre := action.GetDeleteOptions().Preconditions
	if pre == nil || pre.UID == nil || *pre.UID != "api-uid" {
		t.Fatalf("expected original UID precondition, got %+v", pre)
	}

	records := m.historyStore.Records()
	if len(records) != 1 || records[0].Type != components.OpDeleteResource ||
		records[0].Namespace != "apps" || records[0].Resource != "api-1" || records[0].Undoable {
		t.Fatalf("unexpected history: %+v", records)
	}

	if refresh == nil {
		t.Fatal("successful deletion should refresh panels")
	}

	m.Update(refresh())

	actions = clientset.Actions()
	if len(actions) != 2 || !actions[1].Matches("list", "pods") || actions[1].GetNamespace() != "" {
		t.Fatalf("expected a refresh across all namespaces, got %v", actions)
	}

	if !panel.NavigateTo("web-2", "default") || panel.NavigateTo("api-1", "apps") {
		t.Fatal("only web-2 should remain after refresh")
	}
}

// The fake tracker does not enforce UID preconditions.
func conflictOnUIDMismatch(pod *corev1.Pod) k8stesting.ReactionFunc {
	return func(a k8stesting.Action) (bool, runtime.Object, error) {
		action, ok := a.(k8stesting.DeleteAction)
		if !ok || action.GetName() != pod.Name || action.GetNamespace() != pod.Namespace {
			return false, nil, nil
		}

		pre := action.GetDeleteOptions().Preconditions
		if pre == nil || pre.UID == nil || *pre.UID == pod.UID {
			return false, nil, nil
		}

		return true, nil, apierrors.NewConflict(corev1.Resource("pods"), pod.Name, nil)
	}
}

func TestDeleteStaleSelection(t *testing.T) {
	for _, tt := range []struct {
		name     string
		recreate bool
	}{
		{"not found", false},
		{"recreated with another UID", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			pod := &corev1.Pod{
				ObjectMeta: metav1.ObjectMeta{Name: "api-1", Namespace: "default", UID: "old"},
			}
			m, clientset := newDeleteTestModel(pod)
			m.Update(m.panels[0].Refresh()())
			m.Update(runeKey('D'))

			pods := clientset.CoreV1().Pods(pod.Namespace)
			if err := pods.Delete(t.Context(), pod.Name, metav1.DeleteOptions{}); err != nil {
				t.Fatal(err)
			}

			if tt.recreate {
				replacement := pod.DeepCopy()
				replacement.UID = "new"

				if _, err := pods.Create(
					t.Context(),
					replacement,
					metav1.CreateOptions{},
				); err != nil {
					t.Fatal(err)
				}

				clientset.PrependReactor("delete", "pods", conflictOnUIDMismatch(replacement))
			}

			m.Update(m.panels[0].Refresh()())
			clientset.ClearActions()

			_, cmd := m.Update(runeKey('y'))
			if cmd == nil {
				t.Fatal("expected a delete for the original selection")
			}

			_, refresh := m.Update(cmd())
			if refresh != nil || m.historyStore.Len() != 0 || len(clientset.Actions()) != 1 {
				t.Fatal("stale deletion must not be recorded, retried or followed by refresh")
			}

			if view := m.View(); !strings.Contains(view, "stale selection") {
				t.Fatalf("missing stale selection warning:\n%s", view)
			}

			if tt.recreate {
				current, err := pods.Get(t.Context(), pod.Name, metav1.GetOptions{})
				if err != nil || current.UID != "new" {
					t.Fatalf("replacement was not preserved: %v, %v", current, err)
				}
			}
		})
	}
}

func TestDeleteCancellation(t *testing.T) {
	m, clientset := newDeleteTestModel(
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "api-1", Namespace: "default", UID: "api-uid"},
		},
	)
	m.Update(m.panels[0].Refresh()())
	clientset.ClearActions()

	for _, key := range []tea.KeyMsg{runeKey('n'), {Type: tea.KeyEsc}, {Type: tea.KeyEnter}} {
		m.Update(runeKey('D'))

		if m.viewMode != ViewConfirm {
			t.Fatal("expected delete confirmation")
		}

		_, cmd := m.Update(key)
		if cmd != nil || m.viewMode != ViewNormal ||
			len(clientset.Actions()) != 0 || m.historyStore.Len() != 0 {
			t.Fatalf("expected %q to cancel without side effects", key)
		}
	}
}

func TestDeleteRequiresSupportedResourceWithUID(t *testing.T) {
	m, clientset := newDeleteTestModel(
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "api-1", Namespace: "default"}},
		&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "worker", UID: "node-uid"}},
		&corev1.Event{
			ObjectMeta: metav1.ObjectMeta{Name: "event", Namespace: "default", UID: "event-uid"},
		},
	)

	for _, panel := range []panels.Panel{
		m.panels[0],
		panels.NewNodesPanel(m.k8sClient, m.styles),
		panels.NewEventsPanel(m.k8sClient, m.styles),
	} {
		m.panels[0] = panel
		m.Update(panel.Refresh()())

		if panel.SelectedItem() == nil {
			t.Fatalf("missing test resource for %s", panel.Title())
		}

		clientset.ClearActions()

		_, cmd := m.Update(runeKey('D'))
		if cmd != nil || m.viewMode != ViewNormal ||
			len(clientset.Actions()) != 0 || m.historyStore.Len() != 0 {
			t.Errorf("%s: unexpected delete or confirmation", panel.Title())
		}
	}
}
