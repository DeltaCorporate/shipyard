package k8s

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"time"

	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"

	"github.com/shipyard/cli/pkg/names"
)

var registrySecrets = metav1.ListOptions{
	FieldSelector: fields.OneTermEqualSelector("type", string(corev1.SecretTypeDockerConfigJson)).String(),
}

// SavedAtAnnotation tells when the user saved the credentials of a registry secret.
const SavedAtAnnotation = "shipyard.saved-at"

// RegistryAccount is what a registry secret opens. It is empty for a secret that Shipyard did not
// write for the app.
type RegistryAccount struct {
	Registry, Username string
	SavedAt            time.Time
}

// RegistryAccounts reads the registry secrets of an app.
func (c *Client) RegistryAccounts(app, namespace string, secrets []string) (map[string]RegistryAccount, error) {
	found := map[string]RegistryAccount{}
	for _, name := range secrets {
		found[name] = RegistryAccount{}
		secret, err := c.clientset.CoreV1().Secrets(namespace).Get(context.TODO(), name, metav1.GetOptions{})
		if k8serrors.IsNotFound(err) || k8serrors.IsForbidden(err) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("failed to get registry secret %s: %w", name, err)
		}
		var config struct {
			Auths map[string]struct{ Username string }
		}
		if !ownedBy(secret, app) || json.Unmarshal(secret.Data[corev1.DockerConfigJsonKey], &config) != nil || len(config.Auths) != 1 {
			continue
		}
		savedAt, _ := time.Parse(time.RFC3339, secret.Annotations[SavedAtAnnotation]) // older versions have none
		for registry, account := range config.Auths {
			found[name] = RegistryAccount{Registry: registry, Username: account.Username, SavedAt: savedAt}
		}
	}
	return found, nil
}

// ownedBy tells whether Shipyard wrote a secret for an app. v0.0.57 used the name of paas.yaml.
func ownedBy(secret *corev1.Secret, app string) bool {
	return secret.Labels["managed-by"] == "shipyard" && names.DNS(secret.Labels["app"]) == app
}

// updateCopiedSecrets copies the registry secrets that an app uses, and that users created in the
// default namespace. The copies of an earlier deploy get the current content.
func (c *Client) updateCopiedSecrets(app, namespace string) error {
	if namespace == metav1.NamespaceDefault {
		return nil
	}
	needed, err := c.GetImagePullSecrets(app, namespace)
	if err != nil {
		return err
	}
	needed = append(needed, c.pullSecrets...)
	// The pods also use those of their service account
	account, err := c.clientset.CoreV1().ServiceAccounts(namespace).Get(context.TODO(), "default", metav1.GetOptions{})
	if err == nil {
		for _, secret := range account.ImagePullSecrets {
			needed = append(needed, secret.Name)
		}
	} else if !k8serrors.IsNotFound(err) && !k8serrors.IsForbidden(err) {
		return err
	}

	target := c.clientset.CoreV1().Secrets(namespace)
	for _, name := range needed {
		current, err := target.Get(context.TODO(), name, metav1.GetOptions{})
		missing := k8serrors.IsNotFound(err)
		if err != nil && !missing {
			return err
		}
		if !missing && current.Annotations[copiedFromAnnotation] == "" {
			continue
		}
		original, err := c.clientset.CoreV1().Secrets(metav1.NamespaceDefault).Get(context.TODO(), name, metav1.GetOptions{})
		if k8serrors.IsNotFound(err) {
			continue
		}
		if err != nil {
			return err
		}
		if original.Type != corev1.SecretTypeDockerConfigJson {
			continue
		}
		if missing {
			_, err = target.Create(context.TODO(), &corev1.Secret{
				ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace,
					Annotations: map[string]string{copiedFromAnnotation: metav1.NamespaceDefault}},
				Type: original.Type,
				Data: original.Data,
			}, metav1.CreateOptions{})
		} else if !bytes.Equal(current.Data[corev1.DockerConfigJsonKey], original.Data[corev1.DockerConfigJsonKey]) {
			current.Data = original.Data
			_, err = target.Update(context.TODO(), current, metav1.UpdateOptions{})
		} else {
			continue
		}
		if err != nil {
			return fmt.Errorf("failed to copy secret %s to namespace %s: %w", name, namespace, err)
		}
		fmt.Printf("📋 Copied registry secret %s to namespace %s\n", name, namespace)
	}
	return nil
}

// cleanRegistrySecrets removes from the namespace of an app the registry secrets that Shipyard put
// there and that nothing uses. Older versions copied those of every app, and those of the default
// namespace. People may have used these copies for their own work: in a namespace that has
// anything else than this app, only the secrets of the app go.
func (c *Client) cleanRegistrySecrets(app string) error {
	if c.namespace == metav1.NamespaceDefault {
		return nil // users keep their own there
	}
	secrets, err := c.clientset.CoreV1().Secrets(c.namespace).List(context.TODO(), registrySecrets)
	if err != nil {
		return ignoreForbidden(err)
	}
	var own, copies []corev1.Secret
	for _, secret := range secrets.Items {
		if secret.Type != corev1.SecretTypeDockerConfigJson {
			continue
		}
		if ownedBy(&secret, app) {
			own = append(own, secret)
			continue
		}
		copied, err := c.isCopy(&secret)
		if err != nil {
			return ignoreForbidden(err)
		}
		// Another app of this namespace may be starting its first deploy
		if copied && time.Since(secret.CreationTimestamp.Time) > time.Hour {
			copies = append(copies, secret)
		}
	}
	if len(own)+len(copies) == 0 {
		return nil
	}
	if len(copies) > 0 {
		foreign, err := c.findForeignResource(app)
		if err != nil && !k8serrors.IsForbidden(err) {
			return err
		}
		if err != nil || foreign != "" {
			copies = nil // we cannot know
		}
	}
	used, err := c.usedSecrets()
	if err != nil {
		return ignoreForbidden(err)
	}
	for _, secret := range append(own, copies...) {
		if used[secret.Name] {
			continue
		}
		err := c.clientset.CoreV1().Secrets(c.namespace).Delete(context.TODO(), secret.Name, metav1.DeleteOptions{
			Preconditions: &metav1.Preconditions{ResourceVersion: &secret.ResourceVersion}})
		if err != nil && !k8serrors.IsNotFound(err) && !k8serrors.IsConflict(err) {
			return ignoreForbidden(err)
		}
		if err == nil {
			fmt.Printf("🗑️  Removed registry secret %s/%s, which nothing used\n", c.namespace, secret.Name)
		}
	}
	return nil
}

// isCopy tells whether an older version copied a registry secret here. v0.0.57 did not mark them,
// but they are the same as in the default namespace.
func (c *Client) isCopy(secret *corev1.Secret) (bool, error) {
	if secret.Labels["managed-by"] == "shipyard" || secret.Annotations[copiedFromAnnotation] != "" {
		return true, nil
	}
	original, err := c.clientset.CoreV1().Secrets(metav1.NamespaceDefault).Get(context.TODO(), secret.Name, metav1.GetOptions{})
	if k8serrors.IsNotFound(err) {
		return false, nil
	}
	return err == nil && reflect.DeepEqual(original.Data, secret.Data), err
}

// usedSecrets returns the secrets that the pods and workloads of the namespace refer to.
func (c *Client) usedSecrets() (map[string]bool, error) {
	used := map[string]bool{}
	add := func(spec corev1.PodSpec) {
		for _, reference := range spec.ImagePullSecrets {
			used[reference.Name] = true
		}
		for _, volume := range spec.Volumes {
			if volume.Secret != nil {
				used[volume.Secret.SecretName] = true
			}
			if volume.Projected != nil {
				for _, source := range volume.Projected.Sources {
					if source.Secret != nil {
						used[source.Secret.Name] = true
					}
				}
			}
		}
		for _, container := range append(append([]corev1.Container{}, spec.InitContainers...), spec.Containers...) {
			for _, source := range container.EnvFrom {
				if source.SecretRef != nil {
					used[source.SecretRef.Name] = true
				}
			}
			for _, variable := range container.Env {
				if variable.ValueFrom != nil && variable.ValueFrom.SecretKeyRef != nil {
					used[variable.ValueFrom.SecretKeyRef.Name] = true
				}
			}
		}
	}
	ctx, all := context.TODO(), metav1.ListOptions{}
	pods, err := c.clientset.CoreV1().Pods(c.namespace).List(ctx, all)
	if err != nil {
		return nil, err
	}
	for _, item := range pods.Items {
		if item.DeletionTimestamp == nil { // a pod that stops pulls nothing
			add(item.Spec)
		}
	}
	accounts, err := c.clientset.CoreV1().ServiceAccounts(c.namespace).List(ctx, all)
	if err != nil {
		return nil, err
	}
	for _, item := range accounts.Items {
		add(corev1.PodSpec{ImagePullSecrets: item.ImagePullSecrets})
		for _, secret := range item.Secrets {
			used[secret.Name] = true
		}
	}
	deployments, err := c.clientset.AppsV1().Deployments(c.namespace).List(ctx, all)
	if err != nil {
		return nil, err
	}
	for _, item := range deployments.Items {
		add(item.Spec.Template.Spec)
	}
	replicaSets, err := c.clientset.AppsV1().ReplicaSets(c.namespace).List(ctx, all)
	if err != nil {
		return nil, err
	}
	for _, item := range replicaSets.Items {
		if metav1.GetControllerOf(&item) == nil { // the others are old versions of a deployment
			add(item.Spec.Template.Spec)
		}
	}
	statefulSets, err := c.clientset.AppsV1().StatefulSets(c.namespace).List(ctx, all)
	if err != nil {
		return nil, err
	}
	for _, item := range statefulSets.Items {
		add(item.Spec.Template.Spec)
	}
	daemonSets, err := c.clientset.AppsV1().DaemonSets(c.namespace).List(ctx, all)
	if err != nil {
		return nil, err
	}
	for _, item := range daemonSets.Items {
		add(item.Spec.Template.Spec)
	}
	jobs, err := c.clientset.BatchV1().Jobs(c.namespace).List(ctx, all)
	if err != nil {
		return nil, err
	}
	for _, item := range jobs.Items {
		add(item.Spec.Template.Spec)
	}
	cronJobs, err := c.clientset.BatchV1().CronJobs(c.namespace).List(ctx, all)
	if err != nil {
		return nil, err
	}
	for _, item := range cronJobs.Items {
		add(item.Spec.JobTemplate.Spec.Template.Spec)
	}
	return used, nil
}

func ignoreForbidden(err error) error {
	if k8serrors.IsForbidden(err) {
		return nil
	}
	return err
}
