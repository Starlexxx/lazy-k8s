package k8s

import (
	"context"
	"errors"

	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

var (
	ErrDeleteUnsupported = errors.New("deletion is not supported for this resource")
	ErrDeleteIdentity    = errors.New("cannot delete a resource without a name and UID")
	ErrDeleteNamespace   = errors.New("cannot delete a namespaced resource without a namespace")
)

type PreparedDelete struct {
	Kind      string
	Namespace string
	Name      string
	UID       types.UID
	Execute   func(context.Context) error
}

type deleteFunc func(context.Context, string, metav1.DeleteOptions) error

// PrepareDelete binds the current client and object identity before confirmation.
// Neither a panel refresh nor a context switch can retarget the request.
func (c *Client) PrepareDelete(item metav1.Object) (PreparedDelete, error) {
	if item == nil || item.GetName() == "" || item.GetUID() == "" {
		return PreparedDelete{}, ErrDeleteIdentity
	}

	name, ns, uid := item.GetName(), item.GetNamespace(), item.GetUID()

	kind, remove := c.deleteMethod(item, ns)
	if remove == nil {
		return PreparedDelete{}, ErrDeleteUnsupported
	}

	switch item.(type) {
	case *corev1.PersistentVolume, *corev1.Namespace:
		ns = ""
	default:
		if ns == "" {
			return PreparedDelete{}, ErrDeleteNamespace
		}
	}

	opts := metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid}}

	if _, ok := item.(*batchv1.Job); ok {
		propagation := metav1.DeletePropagationBackground
		opts.PropagationPolicy = &propagation
	}

	return PreparedDelete{
		Kind:      kind,
		Namespace: ns,
		Name:      name,
		UID:       uid,
		Execute: func(ctx context.Context) error {
			return remove(ctx, name, opts)
		},
	}, nil
}

func (c *Client) deleteMethod(item metav1.Object, ns string) (string, deleteFunc) {
	switch item.(type) {
	case *appsv1.Deployment:
		return "Deployment", c.clientset.AppsV1().Deployments(ns).Delete
	case *appsv1.StatefulSet:
		return "StatefulSet", c.clientset.AppsV1().StatefulSets(ns).Delete
	case *appsv1.DaemonSet:
		return "DaemonSet", c.clientset.AppsV1().DaemonSets(ns).Delete
	case *batchv1.Job:
		return "Job", c.clientset.BatchV1().Jobs(ns).Delete
	case *batchv1.CronJob:
		return "CronJob", c.clientset.BatchV1().CronJobs(ns).Delete
	case *networkingv1.Ingress:
		return "Ingress", c.clientset.NetworkingV1().Ingresses(ns).Delete
	case *networkingv1.NetworkPolicy:
		return "NetworkPolicy", c.clientset.NetworkingV1().NetworkPolicies(ns).Delete
	case *autoscalingv2.HorizontalPodAutoscaler:
		return "HorizontalPodAutoscaler", c.clientset.AutoscalingV2().
			HorizontalPodAutoscalers(ns).
			Delete
	default:
		return c.coreDeleteMethod(item, ns)
	}
}

func (c *Client) coreDeleteMethod(item metav1.Object, ns string) (string, deleteFunc) {
	switch item.(type) {
	case *corev1.Pod:
		return "Pod", c.clientset.CoreV1().Pods(ns).Delete
	case *corev1.Service:
		return "Service", c.clientset.CoreV1().Services(ns).Delete
	case *corev1.ConfigMap:
		return "ConfigMap", c.clientset.CoreV1().ConfigMaps(ns).Delete
	case *corev1.Secret:
		return "Secret", c.clientset.CoreV1().Secrets(ns).Delete
	case *corev1.ServiceAccount:
		return "ServiceAccount", c.clientset.CoreV1().ServiceAccounts(ns).Delete
	case *corev1.PersistentVolumeClaim:
		return "PersistentVolumeClaim", c.clientset.CoreV1().PersistentVolumeClaims(ns).Delete
	case *corev1.PersistentVolume:
		return "PersistentVolume", c.clientset.CoreV1().PersistentVolumes().Delete
	case *corev1.Namespace:
		return "Namespace", c.clientset.CoreV1().Namespaces().Delete
	default:
		return "", nil
	}
}
