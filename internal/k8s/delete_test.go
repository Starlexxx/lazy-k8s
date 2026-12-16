package k8s

import (
	"errors"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestPrepareDeleteBindsClientAndResource(t *testing.T) {
	for _, tt := range []struct {
		item interface {
			metav1.Object
			runtime.Object
		}
		kind, resource, namespace string
	}{
		{&corev1.Pod{}, "Pod", "pods", "team"},
		{&corev1.Service{}, "Service", "services", "team"},
		{&corev1.ConfigMap{}, "ConfigMap", "configmaps", "team"},
		{&corev1.Secret{}, "Secret", "secrets", "team"},
		{&corev1.ServiceAccount{}, "ServiceAccount", "serviceaccounts", "team"},
		{&corev1.PersistentVolumeClaim{}, "PersistentVolumeClaim", "persistentvolumeclaims", "team"},
		{&corev1.PersistentVolume{}, "PersistentVolume", "persistentvolumes", ""},
		{&corev1.Namespace{}, "Namespace", "namespaces", ""},
		{&appsv1.Deployment{}, "Deployment", "deployments", "team"},
		{&appsv1.StatefulSet{}, "StatefulSet", "statefulsets", "team"},
		{&appsv1.DaemonSet{}, "DaemonSet", "daemonsets", "team"},
		{&batchv1.Job{}, "Job", "jobs", "team"},
		{&batchv1.CronJob{}, "CronJob", "cronjobs", "team"},
		{&networkingv1.Ingress{}, "Ingress", "ingresses", "team"},
		{&networkingv1.NetworkPolicy{}, "NetworkPolicy", "networkpolicies", "team"},
		{
			&autoscalingv2.HorizontalPodAutoscaler{},
			"HorizontalPodAutoscaler", "horizontalpodautoscalers", "team",
		},
	} {
		t.Run(tt.kind, func(t *testing.T) {
			tt.item.SetName("original")
			tt.item.SetNamespace(tt.namespace)
			tt.item.SetUID("uid-1")

			original := fake.NewSimpleClientset(tt.item)
			client := createTestClient(original)

			request, err := client.PrepareDelete(tt.item)
			if err != nil {
				t.Fatal(err)
			}

			if len(original.Actions()) != 0 {
				t.Fatal("preparing a deletion issued an API request")
			}

			other := fake.NewSimpleClientset()
			client.clientset = other

			tt.item.SetName("replacement")
			tt.item.SetNamespace("other")
			tt.item.SetUID("uid-2")

			if request.Kind != tt.kind || request.Namespace != tt.namespace ||
				request.Name != "original" || request.UID != "uid-1" {
				t.Fatalf("unexpected confirmation target: %+v", request)
			}

			if err := request.Execute(t.Context()); err != nil {
				t.Fatal(err)
			}

			actions := original.Actions()
			if len(actions) != 1 || len(other.Actions()) != 0 {
				t.Fatalf(
					"expected one request on original client, got %v and %v",
					actions,
					other.Actions(),
				)
			}

			action, ok := actions[0].(k8stesting.DeleteAction)
			if !ok || !action.Matches("delete", tt.resource) ||
				action.GetNamespace() != tt.namespace || action.GetName() != "original" {
				t.Fatalf("unexpected delete action: %+v", actions[0])
			}

			opts := action.GetDeleteOptions()
			if p := opts.Preconditions; p == nil || p.UID == nil || *p.UID != "uid-1" {
				t.Errorf("missing original UID precondition: %+v", p)
			}

			if tt.kind == "Job" {
				if opts.PropagationPolicy == nil ||
					*opts.PropagationPolicy != metav1.DeletePropagationBackground {
					t.Error("expected background propagation for Job")
				}
			} else if opts.PropagationPolicy != nil {
				t.Errorf("unexpected propagation policy: %s", *opts.PropagationPolicy)
			}
		})
	}
}

func TestPrepareDeleteRejectsInvalidTargets(t *testing.T) {
	meta := metav1.ObjectMeta{Name: "test", UID: "uid-1"}
	noUID := metav1.ObjectMeta{Name: "test", Namespace: "team"}

	for _, tt := range []struct {
		name string
		item metav1.Object
		want error
	}{
		{"nil", nil, ErrDeleteIdentity},
		{"no name", &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{UID: "uid-1"}}, ErrDeleteIdentity},
		{"no UID", &corev1.Pod{ObjectMeta: noUID}, ErrDeleteIdentity},
		{"no namespace", &corev1.Pod{ObjectMeta: meta}, ErrDeleteNamespace},
		{"node", &corev1.Node{ObjectMeta: meta}, ErrDeleteUnsupported},
		{"event", &corev1.Event{ObjectMeta: meta}, ErrDeleteUnsupported},
	} {
		t.Run(tt.name, func(t *testing.T) {
			clientset := fake.NewSimpleClientset()
			client := createTestClient(clientset)

			request, err := client.PrepareDelete(tt.item)
			if !errors.Is(err, tt.want) || request.Execute != nil || len(clientset.Actions()) != 0 {
				t.Fatalf("PrepareDelete() = %+v, %v; want no request and %v", request, err, tt.want)
			}
		})
	}
}
