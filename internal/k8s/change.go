package k8s

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	autoscalingv1 "k8s.io/api/autoscaling/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

var (
	errMissingIdentity = errors.New("missing UID or resource version")
	errReplaced        = errors.New("resource was replaced (UID changed)")
	errFieldChanged    = errors.New("field changed since the operation")
	errNotRestored     = errors.New("server did not restore the requested value")
)

type FieldChange[T comparable] struct {
	UID    types.UID
	Field  string
	Before T
	After  T
}

type FieldUpdate[T comparable] struct {
	value T
	undo  *FieldChange[T]
}

func Set[T comparable](value T) FieldUpdate[T] {
	return FieldUpdate[T]{value: value}
}

func (c FieldChange[T]) Reverse() FieldUpdate[T] {
	return FieldUpdate[T]{value: c.Before, undo: &c}
}

// Use the latest resourceVersion for the write: unrelated status changes
// since the original edit do not invalidate an otherwise safe undo.
func (u FieldUpdate[T]) prepare(
	obj metav1.Object, field string, current T,
) (FieldChange[T], error) {
	var change FieldChange[T]
	if obj.GetUID() == "" || obj.GetResourceVersion() == "" {
		return change, errMissingIdentity
	}

	if prev := u.undo; prev != nil {
		if prev.UID != obj.GetUID() {
			return change, errReplaced
		}

		if prev.Field != field || prev.After != current {
			return change, fmt.Errorf("%s: %w (expected %v, got %v)",
				field, errFieldChanged, prev.After, current)
		}
	}

	return FieldChange[T]{UID: obj.GetUID(), Field: field, Before: current}, nil
}

func (u FieldUpdate[T]) result(
	change FieldChange[T], obj metav1.Object, actual T,
) (FieldChange[T], error) {
	if obj.GetUID() != change.UID {
		return FieldChange[T]{}, errReplaced
	}

	if u.undo != nil && actual != u.value {
		return FieldChange[T]{}, errNotRestored
	}

	change.After = actual

	return change, nil
}

type patchClient[O metav1.Object] interface {
	Get(context.Context, string, metav1.GetOptions) (O, error)
	Patch(
		context.Context,
		string,
		types.PatchType,
		[]byte,
		metav1.PatchOptions,
		...string,
	) (O, error)
}

func patchField[O metav1.Object, T comparable](
	ctx context.Context,
	client patchClient[O],
	name, field string,
	update FieldUpdate[T],
	value func(O) T,
) (FieldChange[T], error) {
	obj, err := client.Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return FieldChange[T]{}, err
	}

	change, err := update.prepare(obj, field, value(obj))
	if err != nil {
		return FieldChange[T]{}, err
	}

	patch, err := json.Marshal(map[string]any{
		"metadata": map[string]any{"uid": change.UID, "resourceVersion": obj.GetResourceVersion()},
		"spec":     map[string]T{field: update.value},
	})
	if err != nil {
		return FieldChange[T]{}, err
	}

	saved, err := client.Patch(
		ctx,
		name,
		types.StrategicMergePatchType,
		patch,
		metav1.PatchOptions{},
	)
	if err != nil {
		return FieldChange[T]{}, err
	}

	return update.result(change, saved, value(saved))
}

type scaleClient interface {
	GetScale(context.Context, string, metav1.GetOptions) (*autoscalingv1.Scale, error)
	UpdateScale(
		context.Context,
		string,
		*autoscalingv1.Scale,
		metav1.UpdateOptions,
	) (*autoscalingv1.Scale, error)
}

func updateScale(
	ctx context.Context,
	client scaleClient,
	name string,
	update FieldUpdate[int32],
) (FieldChange[int32], error) {
	scale, err := client.GetScale(ctx, name, metav1.GetOptions{})
	if err != nil {
		return FieldChange[int32]{}, err
	}

	change, err := update.prepare(scale, "replicas", scale.Spec.Replicas)
	if err != nil {
		return FieldChange[int32]{}, err
	}

	scale.Spec.Replicas = update.value

	saved, err := client.UpdateScale(ctx, name, scale, metav1.UpdateOptions{})
	if err != nil {
		return FieldChange[int32]{}, err
	}

	return update.result(change, saved, saved.Spec.Replicas)
}
