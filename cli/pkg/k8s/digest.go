package k8s

import (
	"context"
	"fmt"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// RunningDigest returns the digest of the image that the current version of an app runs. It is ""
// when the cluster does not know a digest that can be pulled from the repository of the image, or
// when the pods do not all run the same one. That happens after an import of the image, or when
// the server already had it from another repository: it then only gives that name.
func (c *Client) RunningDigest(name, namespace, image string) (string, error) {
	deployment, err := c.clientset.AppsV1().Deployments(namespace).Get(context.TODO(), name, metav1.GetOptions{})
	if err != nil {
		return "", fmt.Errorf("failed to get deployment %s: %w", name, err)
	}
	pods, err := c.newPods(deployment)
	if err != nil {
		return "", fmt.Errorf("failed to get the pods of %s: %w", name, err)
	}
	found := ""
	for _, pod := range pods {
		for _, container := range pod.Status.ContainerStatuses {
			if container.Name != name || container.ImageID == "" {
				continue
			}
			repository, digest, _ := strings.Cut(strings.TrimPrefix(container.ImageID, "docker-pullable://"), "@")
			if digest == "" || fullRepository(repository) != fullRepository(image) || (found != "" && found != digest) {
				return "", nil
			}
			found = digest
		}
	}
	return found, nil
}

// fullRepository returns the repository of an image with its registry, without tag nor digest.
func fullRepository(image string) string {
	image, _, _ = strings.Cut(image, "@")
	if colon := strings.LastIndex(image, ":"); colon > strings.LastIndex(image, "/") {
		image = image[:colon]
	}
	registry, rest, found := strings.Cut(image, "/")
	switch {
	case !found:
		return "docker.io/library/" + image
	case registry == "docker.io" || registry == "index.docker.io":
		return fullRepository(rest)
	case !strings.ContainsAny(registry, ".:") && registry != "localhost":
		return "docker.io/" + image
	}
	return image
}
