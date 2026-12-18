package k8s

import (
	"bufio"
	"context"
	"errors"
	"io"
	"sync"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"
)

const (
	logStreamBufferSize     = 100
	maxConcurrentLogStreams = 5
)

var errInvalidLogSelector = errors.New("workload logs require a valid, non-empty pod selector")

type LogOptions struct {
	Container    string
	Follow       bool
	TailLines    int64
	Previous     bool
	Timestamps   bool
	SinceSeconds *int64
}

type LogEvent struct {
	// Pod is set only for workload events, including per-pod errors.
	Pod string
	// +1 on successful open, -1 on close, zero for log lines and errors.
	ConnectedDelta int
	// Content includes the trailing LF when present. A final unterminated line
	// precedes any read error, which is delivered as a separate message.
	Content string
	Error   error
}

func (c *Client) StreamPodLogs(
	ctx context.Context,
	namespace, podName string,
	opts LogOptions,
) (<-chan LogEvent, error) {
	stream, err := c.openPodLogs(ctx, namespace, podName, opts)
	if err != nil {
		return nil, err
	}

	events := make(chan LogEvent, logStreamBufferSize)

	go func() {
		defer close(events)

		pumpLogLines(ctx, stream, "", events)
	}()

	return events, nil
}

// StreamWorkloadLogs lists matching pods once and returns the total before
// any stream has to open. Queued pods start when a worker becomes available.
func (c *Client) StreamWorkloadLogs(
	ctx context.Context,
	namespace, selector string,
	opts LogOptions,
) (<-chan LogEvent, int, error) {
	parsed, err := labels.Parse(selector)
	if err != nil || parsed.Empty() {
		return nil, 0, errInvalidLogSelector
	}

	namespace = c.ns(namespace)

	pods, err := c.ListPodsBySelector(ctx, namespace, selector)
	if err != nil {
		return nil, 0, err
	}

	pending := make(chan string, len(pods))
	for i := range pods {
		pending <- pods[i].Name
	}

	close(pending)

	events := make(chan LogEvent, logStreamBufferSize)

	var workers sync.WaitGroup

	for range min(len(pods), maxConcurrentLogStreams) {
		workers.Go(func() {
			for pod := range pending {
				if ctx.Err() != nil {
					return
				}

				stream, err := c.openPodLogs(ctx, namespace, pod, opts)
				if err != nil {
					sendLogEvent(ctx, events, LogEvent{Pod: pod, Error: err})

					continue
				}

				pumpLogLines(ctx, stream, pod, events)
			}
		})
	}

	go func() {
		workers.Wait()
		close(events)
	}()

	return events, len(pods), nil
}

func (c *Client) openPodLogs(
	ctx context.Context,
	namespace, podName string,
	opts LogOptions,
) (io.ReadCloser, error) {
	podLogOpts := &corev1.PodLogOptions{
		Container:    opts.Container,
		Follow:       opts.Follow,
		Previous:     opts.Previous,
		Timestamps:   opts.Timestamps,
		SinceSeconds: opts.SinceSeconds,
	}

	if opts.TailLines > 0 {
		podLogOpts.TailLines = &opts.TailLines
	}

	return c.clientset.CoreV1().Pods(c.ns(namespace)).GetLogs(podName, podLogOpts).Stream(ctx)
}

func sendLogEvent(ctx context.Context, events chan<- LogEvent, event LogEvent) bool {
	select {
	case <-ctx.Done():
		return false
	case events <- event:
		return true
	}
}

func pumpLogLines(ctx context.Context, stream io.ReadCloser, pod string, events chan<- LogEvent) {
	defer func() { _ = stream.Close() }()

	if pod != "" {
		if !sendLogEvent(ctx, events, LogEvent{Pod: pod, ConnectedDelta: 1}) {
			return
		}

		defer sendLogEvent(ctx, events, LogEvent{Pod: pod, ConnectedDelta: -1})
	}

	reader := bufio.NewReader(stream)

	for {
		line, err := reader.ReadString('\n')

		if ctx.Err() != nil {
			return
		}

		if line != "" && !sendLogEvent(ctx, events, LogEvent{Pod: pod, Content: line}) {
			return
		}

		if err != nil {
			if !errors.Is(err, io.EOF) {
				sendLogEvent(ctx, events, LogEvent{Pod: pod, Error: err})
			}

			return
		}
	}
}
