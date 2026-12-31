package k8s

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// AppEvent is a Kubernetes event about an app or one of its resources.
type AppEvent struct {
	Time      time.Time `json:"time"`
	App       string    `json:"app"`
	Namespace string    `json:"namespace"`
	Kind      string    `json:"kind"`
	Object    string    `json:"object"`
	Type      string    `json:"type"` // normal or warning
	Reason    string    `json:"reason"`
	Message   string    `json:"message"`
	Count     int32     `json:"count"`

	// ID changes when the same event happens again.
	ID string `json:"-"`
}

// AppEvents returns the events of the apps deployed by Shipyard in the namespace of this client,
// oldest first. An empty name means every app.
func (c *Client) AppEvents(name string) ([]AppEvent, error) {
	deployments, err := c.clientset.AppsV1().Deployments(c.namespace).List(context.TODO(), metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to list deployments: %w", namespaceHint(err))
	}
	list, err := c.clientset.CoreV1().Events(c.namespace).List(context.TODO(), metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to list events: %w", namespaceHint(err))
	}

	var events []AppEvent
	for _, event := range list.Items {
		object := event.InvolvedObject
		owner, managed := "", false
		for _, deployment := range deployments.Items {
			if deployment.Namespace == event.Namespace && len(deployment.Name) > len(owner) &&
				belongsTo(object.Kind, object.Name, deployment.Name) {
				owner, managed = deployment.Name, deployment.Labels["managed-by"] == "shipyard"
			}
		}
		if !managed || (name != "" && owner != name) {
			continue
		}
		when, count := lastSeen(event)
		events = append(events, AppEvent{
			Time: when, App: owner, Namespace: event.Namespace, Kind: object.Kind, Object: object.Name,
			Type: strings.ToLower(event.Type), Reason: event.Reason, Message: event.Message, Count: count,
			ID: fmt.Sprintf("%s/%s/%d/%d", event.Namespace, event.Name, count, when.UnixNano()),
		})
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].Time.Before(events[j].Time) })
	return events, nil
}

// Kubernetes builds the names of ReplicaSets and pods with these letters only, so that
// blog-backup-x7k2p, the pod of a Job, is not one of blog.
const generated = "[bcdfghjklmnpqrstvwxz2456789]"

var (
	replicaSetSuffix = regexp.MustCompile("^-" + generated + "{1,10}$")
	podSuffix        = regexp.MustCompile("^-" + generated + "{1,10}-" + generated + "{5}$")
)

// belongsTo tells from its name whether an object is part of an app: it may be gone already.
func belongsTo(kind, object, app string) bool {
	switch kind {
	case "Deployment", "Service":
		return object == app
	case "HorizontalPodAutoscaler":
		return object == app+"-hpa"
	case "Ingress", "Certificate":
		return object == app || strings.HasPrefix(object, app+"-")
	case "ReplicaSet":
		return strings.HasPrefix(object, app) && replicaSetSuffix.MatchString(object[len(app):])
	case "Pod":
		if len(object) == 63 && len(app) > 46 { // Kubernetes cut the name before the last 5 letters
			return strings.HasPrefix(object[:58], app[:min(len(app), 58)])
		}
		return strings.HasPrefix(object, app) && podSuffix.MatchString(object[len(app):])
	default:
		return false
	}
}

// lastSeen reads both ways of dating events: controllers fill one or the other.
func lastSeen(event corev1.Event) (time.Time, int32) {
	count := event.Count
	if event.Series != nil {
		if event.Series.Count > count {
			count = event.Series.Count
		}
		if !event.Series.LastObservedTime.IsZero() {
			return event.Series.LastObservedTime.Time, count
		}
	}
	if count == 0 {
		count = 1
	}
	switch {
	case !event.LastTimestamp.IsZero():
		return event.LastTimestamp.Time, count
	case !event.EventTime.IsZero():
		return event.EventTime.Time, count
	default:
		return event.CreationTimestamp.Time, count
	}
}
