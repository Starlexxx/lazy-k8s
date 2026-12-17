package ui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	autoscalingv1 "k8s.io/api/autoscaling/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
	"k8s.io/utils/ptr"

	"github.com/Starlexxx/lazy-k8s/internal/k8s"
	"github.com/Starlexxx/lazy-k8s/internal/ui/components"
	"github.com/Starlexxx/lazy-k8s/internal/ui/panels"
)

func requireCmd(t *testing.T, m *Model, msg tea.Msg) tea.Cmd {
	t.Helper()

	_, cmd := m.Update(msg)
	if cmd == nil {
		t.Fatalf("no command for %T:\n%s", msg, m.View())
	}

	return cmd
}

func TestUndoScaleUsesServerValuesAndLatestVersion(t *testing.T) {
	for _, tt := range []struct {
		resource string
		request  tea.Msg
	}{
		{"deployments/scale", panels.ScaleRequestMsg{Namespace: "apps", DeploymentName: "web", CurrentReplicas: 1}},
		{"statefulsets/scale", panels.ScaleStatefulSetRequestMsg{Namespace: "apps", StatefulSetName: "web", CurrentReplicas: 1}},
	} {
		t.Run(tt.resource, func(t *testing.T) {
			client := fake.NewSimpleClientset()
			scale := &autoscalingv1.Scale{
				ObjectMeta: metav1.ObjectMeta{
					Name:            "web",
					Namespace:       "apps",
					UID:             "original",
					ResourceVersion: "v1",
				},
				Spec: autoscalingv1.ScaleSpec{Replicas: 2},
			}

			client.PrependReactor(
				"get",
				tt.resource,
				func(a k8stesting.Action) (bool, runtime.Object, error) {
					get, ok := a.(k8stesting.GetAction)
					if !ok || get.GetName() != "web" || get.GetNamespace() != "apps" {
						t.Fatalf("unexpected scale target: %+v", a)
					}

					return true, scale.DeepCopy(), nil
				},
			)
			client.PrependReactor(
				"update",
				tt.resource,
				func(a k8stesting.Action) (bool, runtime.Object, error) {
					update, ok := a.(k8stesting.UpdateAction)
					if !ok {
						t.Fatalf("unexpected scale update: %T", a)
					}

					saved, ok := update.GetObject().(*autoscalingv1.Scale)
					if !ok || saved.UID != scale.UID ||
						saved.ResourceVersion != scale.ResourceVersion {
						t.Fatalf("scale write lost UID or version: %+v", saved)
					}

					scale = saved.DeepCopy()
					if scale.Spec.Replicas == 4 {
						// Admission may change the submitted replica count.
						scale.Spec.Replicas = 5
					}

					return true, scale.DeepCopy(), nil
				},
			)

			m := NewModel(k8s.NewTestClient(client), getTestConfig())
			m.Update(wideTestWindow())
			m.Update(runeKey('A'))
			m.Update(tt.request)
			edit := requireCmd(t, m, components.InputSubmitMsg{Value: "4"})
			requireCmd(t, m, edit())

			rec, ok := m.historyStore.Get(0)
			if !ok ||
				rec.Replicas != (k8s.FieldChange[int32]{UID: "original", Field: "replicas", Before: 2, After: 5}) {
				t.Fatalf("expected the API values rather than the panel and input: %+v", rec)
			}

			m.Update(runeKey('H'))

			for _, stale := range []struct {
				meta     metav1.ObjectMeta
				replicas int32
				reason   string
			}{
				{metav1.ObjectMeta{UID: "replacement", ResourceVersion: "v2"}, 5, "UID changed"},
				{metav1.ObjectMeta{UID: "original", ResourceVersion: "v3"}, 6, "field changed"},
				{metav1.ObjectMeta{UID: "original"}, 5, "missing UID or resource version"},
			} {
				scale.UID, scale.ResourceVersion = stale.meta.UID, stale.meta.ResourceVersion
				scale.Spec.Replicas = stale.replicas

				client.ClearActions()

				undo := requireCmd(t, m, runeKey('u'))
				_, refresh := m.Update(undo())

				actions := client.Actions()
				if refresh != nil || len(actions) != 1 || !actions[0].Matches("get", tt.resource) {
					t.Fatalf("stale %s should only be read: %v", tt.resource, actions)
				}

				requireView(t, m, "Undo failed", stale.reason, "[undo]")
			}

			scale.ResourceVersion = "latest"
			undo := requireCmd(t, m, runeKey('u'))
			requireCmd(t, m, undo())
			requireView(t, m, "[undone]")

			if scale.Spec.Replicas != 2 || m.historyStore.Len() != 1 {
				t.Fatalf(
					"expected two replicas and one record, got %+v, %+v",
					scale,
					m.historyStore.Records(),
				)
			}
		})
	}
}

func TestUndoHPALimits(t *testing.T) {
	for _, tt := range []struct {
		field   string
		request tea.Msg
	}{
		{"minReplicas", panels.EditHPAMinReplicasRequestMsg{Namespace: "default", HPAName: "web"}},
		{"maxReplicas", panels.EditHPAMaxReplicasRequestMsg{Namespace: "default", HPAName: "web"}},
	} {
		t.Run(tt.field, func(t *testing.T) {
			client := fake.NewSimpleClientset(&autoscalingv2.HorizontalPodAutoscaler{
				ObjectMeta: metav1.ObjectMeta{
					Name:            "web",
					Namespace:       "default",
					UID:             "hpa",
					ResourceVersion: "v1",
				},
				Spec: autoscalingv2.HorizontalPodAutoscalerSpec{
					MinReplicas: ptr.To(int32(2)),
					MaxReplicas: 8,
				},
			})
			m := NewModel(k8s.NewTestClient(client), getTestConfig())
			m.Update(wideTestWindow())
			m.Update(tt.request)
			edit := requireCmd(t, m, components.InputSubmitMsg{Value: "4"})
			requireCmd(t, m, edit())

			hpas := client.AutoscalingV2().HorizontalPodAutoscalers("default")

			current, err := hpas.Get(t.Context(), "web", metav1.GetOptions{})
			if err != nil {
				t.Fatal(err)
			}

			current.ResourceVersion = "v2"
			if tt.field == "minReplicas" {
				current.Spec.MaxReplicas = 9
			} else {
				current.Spec.MinReplicas = ptr.To(int32(3))
			}

			if _, err := hpas.Update(t.Context(), current, metav1.UpdateOptions{}); err != nil {
				t.Fatal(err)
			}

			client.ClearActions()
			m.Update(runeKey('H'))
			undo := requireCmd(t, m, runeKey('u'))
			requireCmd(t, m, undo())
			requireView(t, m, "[undone]")

			actions := client.Actions()
			if len(actions) != 2 {
				t.Fatalf("expected one GET and one PATCH, got %v", actions)
			}

			patch, ok := actions[1].(k8stesting.PatchAction)
			if !ok {
				t.Fatalf("expected patch, got %T", actions[1])
			}

			var body struct {
				Metadata metav1.ObjectMeta
				Spec     map[string]int32
			}
			if err := json.Unmarshal(patch.GetPatch(), &body); err != nil {
				t.Fatal(err)
			}

			want := map[string]int32{"minReplicas": 2, "maxReplicas": 8}
			if body.Metadata.UID != "hpa" || body.Metadata.ResourceVersion != "v2" ||
				len(body.Spec) != 1 || body.Spec[tt.field] != want[tt.field] {
				t.Fatalf(
					"undo must patch only %s with fresh preconditions: %s",
					tt.field,
					patch.GetPatch(),
				)
			}
		})
	}
}

func TestUndoCronJobConflictAndRetry(t *testing.T) {
	client := fake.NewSimpleClientset(&batchv1.CronJob{
		ObjectMeta: metav1.ObjectMeta{
			Name:            "cleanup",
			Namespace:       "default",
			UID:             "job",
			ResourceVersion: "v1",
		},
	})
	m := NewModel(k8s.NewTestClient(client), getTestConfig())
	m.Update(wideTestWindow())
	edit := requireCmd(
		t,
		m,
		panels.ToggleSuspendCronJobRequestMsg{Namespace: "default", CronJobName: "cleanup"},
	)
	requireCmd(t, m, edit())

	attempts := 0

	client.PrependReactor(
		"patch",
		"cronjobs",
		func(a k8stesting.Action) (bool, runtime.Object, error) {
			attempts++
			if attempts == 1 {
				return true, nil, apierrors.NewConflict(
					a.GetResource().GroupResource(),
					"cleanup",
					nil,
				)
			}

			return false, nil, nil
		},
	)

	m.Update(runeKey('H'))
	first := requireCmd(t, m, runeKey('u'))
	requireView(t, m, "[undoing]")

	for _, msg := range []tea.Msg{runeKey('u'), components.UndoRequestMsg{RecordID: 0}} {
		if _, duplicate := m.Update(msg); duplicate != nil {
			t.Fatal("duplicate undo accepted while pending")
		}
	}

	failed := first()

	requireView(t, m, "[undoing]")

	if _, refresh := m.Update(failed); refresh != nil || attempts != 1 {
		t.Fatal("a conflict must not retry automatically or refresh panels")
	}

	requireView(t, m, "Undo failed: write conflict", "[undo]")
	retry := requireCmd(t, m, runeKey('u'))
	requireCmd(t, m, retry())
	requireView(t, m, "[undone]")

	_, duplicate := m.Update(runeKey('u'))
	if duplicate != nil || attempts != 2 || m.historyStore.Len() != 1 ||
		strings.Contains(m.View(), "Undo failed") {
		t.Fatalf("expected one completed record after retry:\n%s", m.View())
	}

	job, err := client.BatchV1().
		CronJobs("default").
		Get(t.Context(), "cleanup", metav1.GetOptions{})
	if err != nil || ptr.Deref(job.Spec.Suspend, true) {
		t.Fatalf("expected the job to resume: %v, %v", job, err)
	}
}

func TestUndoAcrossContexts(t *testing.T) {
	var suspended atomic.Bool
	suspended.Store(true)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/apis/batch/v1/namespaces/alpha/cronjobs/cleanup" {
			t.Errorf("unexpected request: %s", r.URL)
		}

		if r.Method == http.MethodPatch {
			var patch batchv1.CronJob
			if err := json.NewDecoder(r.Body).Decode(&patch); err != nil ||
				patch.UID != "job" || patch.ResourceVersion != "v1" || patch.Spec.Suspend == nil {
				t.Errorf("invalid CronJob patch: %v, %v", patch, err)
				http.Error(w, "bad patch", http.StatusBadRequest)

				return
			}

			suspended.Store(*patch.Spec.Suspend)
		}

		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(
			w,
			`{"metadata":{"name":"cleanup","namespace":"alpha","uid":"job","resourceVersion":"v1"},
			"spec":{"suspend":%t}}`,
			suspended.Load(),
		)
	}))
	defer server.Close()

	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("undo reached the wrong cluster: %s", r.URL)
	}))
	defer other.Close()

	m, _ := newSessionModel(t, server.URL, other.URL, "")
	edit := requireCmd(t, m, panels.ToggleSuspendCronJobRequestMsg{
		Namespace: "alpha", CronJobName: "cleanup", CurrentSuspend: true,
	})

	switchToContext(m, 'b')

	if _, refresh := m.Update(edit()); refresh != nil || suspended.Load() {
		t.Fatal("late edit should resume the original job without refreshing the new context")
	}

	m.Update(runeKey('H'))
	wrongCluster := requireCmd(t, m, runeKey('u'))
	m.Update(wrongCluster())
	requireView(t, m, `switch back to context "a"`, "[undo]")

	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	switchToContext(m, 'a')
	m.Update(runeKey('H'))
	undo := requireCmd(t, m, runeKey('u'))
	late := undo()

	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	switchToContext(m, 'b')

	if _, refresh := m.Update(late); refresh != nil || !suspended.Load() {
		t.Fatal("undo must restore the original job without refreshing the new context")
	}

	requireView(t, m, "Switched to context: b")
	m.Update(runeKey('H'))
	requireView(t, m, "[undone]")
}
