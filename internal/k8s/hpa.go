package k8s

import (
	"context"
	"fmt"

	autoscalingv2 "k8s.io/api/autoscaling/v2"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/utils/ptr"
)

func (c *Client) ListHPAs(
	ctx context.Context,
	namespace string,
) ([]autoscalingv2.HorizontalPodAutoscaler, error) {
	namespace = c.ns(namespace)

	list, err := c.clientset.AutoscalingV2().
		HorizontalPodAutoscalers(namespace).
		List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}

	return list.Items, nil
}

func (c *Client) ListHPAsAllNamespaces(
	ctx context.Context,
) ([]autoscalingv2.HorizontalPodAutoscaler, error) {
	list, err := c.clientset.AutoscalingV2().
		HorizontalPodAutoscalers("").
		List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}

	return list.Items, nil
}

func (c *Client) GetHPA(
	ctx context.Context,
	namespace, name string,
) (*autoscalingv2.HorizontalPodAutoscaler, error) {
	namespace = c.ns(namespace)

	return c.clientset.AutoscalingV2().
		HorizontalPodAutoscalers(namespace).
		Get(ctx, name, metav1.GetOptions{})
}

func (c *Client) WatchHPAs(ctx context.Context, namespace string) (watch.Interface, error) {
	namespace = c.ns(namespace)

	return c.clientset.AutoscalingV2().
		HorizontalPodAutoscalers(namespace).
		Watch(ctx, metav1.ListOptions{})
}

func (c *Client) DeleteHPA(ctx context.Context, namespace, name string) error {
	namespace = c.ns(namespace)

	return c.clientset.AutoscalingV2().
		HorizontalPodAutoscalers(namespace).
		Delete(ctx, name, metav1.DeleteOptions{})
}

func (c *Client) UpdateHPAMinReplicas(
	ctx context.Context,
	namespace, name string,
	update FieldUpdate[int32],
) (FieldChange[int32], error) {
	hpas := c.clientset.AutoscalingV2().HorizontalPodAutoscalers(c.ns(namespace))

	return patchField(ctx, hpas, name, "minReplicas", update,
		func(hpa *autoscalingv2.HorizontalPodAutoscaler) int32 {
			return ptr.Deref(hpa.Spec.MinReplicas, 1)
		})
}

func (c *Client) UpdateHPAMaxReplicas(
	ctx context.Context,
	namespace, name string,
	update FieldUpdate[int32],
) (FieldChange[int32], error) {
	hpas := c.clientset.AutoscalingV2().HorizontalPodAutoscalers(c.ns(namespace))

	return patchField(ctx, hpas, name, "maxReplicas", update,
		func(hpa *autoscalingv2.HorizontalPodAutoscaler) int32 {
			return hpa.Spec.MaxReplicas
		})
}

func GetHPAReplicaCount(hpa *autoscalingv2.HorizontalPodAutoscaler) string {
	// Defaults to 1 if unset, per Kubernetes convention
	minReplicas := int32(1)
	if hpa.Spec.MinReplicas != nil {
		minReplicas = *hpa.Spec.MinReplicas
	}

	return fmt.Sprintf("%d (%d-%d)",
		hpa.Status.CurrentReplicas,
		minReplicas,
		hpa.Spec.MaxReplicas,
	)
}

func GetHPATargetRef(hpa *autoscalingv2.HorizontalPodAutoscaler) string {
	return fmt.Sprintf("%s/%s",
		hpa.Spec.ScaleTargetRef.Kind,
		hpa.Spec.ScaleTargetRef.Name,
	)
}
