package k8s

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
)

var registrySecrets = metav1.ListOptions{
	FieldSelector: fields.OneTermEqualSelector("type", string(corev1.SecretTypeDockerConfigJson)).String(),
}

// SecretRegistries returns the registry of each secret that Shipyard wrote for an app.
func (c *Client) SecretRegistries(app, namespace string, names []string) (map[string]string, error) {
	found := map[string]string{}
	for _, name := range names {
		secret, err := c.clientset.CoreV1().Secrets(namespace).Get(context.TODO(), name, metav1.GetOptions{})
		if k8serrors.IsNotFound(err) || k8serrors.IsForbidden(err) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("failed to get registry secret %s: %w", name, err)
		}
		var config struct{ Auths map[string]json.RawMessage }
		if secret.Labels["managed-by"] != "shipyard" || secret.Labels["app"] != app ||
			json.Unmarshal(secret.Data[corev1.DockerConfigJsonKey], &config) != nil || len(config.Auths) != 1 {
			continue
		}
		for registry := range config.Auths {
			found[name] = registry
		}
	}
	return found, nil
}

// updateCopiedSecrets copies the registry secrets that an app uses, and that users created in the
// default namespace. The copies of an earlier deploy get the current content.
func (c *Client) updateCopiedSecrets(app, namespace string) error {
	if namespace == metav1.NamespaceDefault {
		return nil
	}
	names, err := c.GetImagePullSecrets(app, namespace)
	if err != nil {
		return err
	}
	// The pods also use those of their service account
	account, err := c.clientset.CoreV1().ServiceAccounts(namespace).Get(context.TODO(), "default", metav1.GetOptions{})
	if err == nil {
		for _, secret := range account.ImagePullSecrets {
			names = append(names, secret.Name)
		}
	} else if !k8serrors.IsNotFound(err) && !k8serrors.IsForbidden(err) {
		return err
	}

	target := c.clientset.CoreV1().Secrets(namespace)
	for _, name := range names {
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
// there and that nothing uses. Older versions copied those of every app.
func (c *Client) cleanRegistrySecrets(app string) error {
	if c.namespace == metav1.NamespaceDefault {
		return nil // users keep their own there
	}
	secrets, err := c.clientset.CoreV1().Secrets(c.namespace).List(context.TODO(), registrySecrets)
	if err != nil {
		return ignoreForbidden(err)
	}
	var candidates []corev1.Secret
	for _, secret := range secrets.Items {
		mine := secret.Labels["managed-by"] == "shipyard" || secret.Annotations[copiedFromAnnotation] != ""
		// Another app of this namespace may be starting its first deploy
		recent := secret.Labels["app"] != app && time.Since(secret.CreationTimestamp.Time) < time.Hour
		if mine && !recent && secret.Type == corev1.SecretTypeDockerConfigJson {
			candidates = append(candidates, secret)
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	used, err := c.usedPullSecrets()
	if err != nil {
		return ignoreForbidden(err) // we cannot know
	}
	for _, secret := range candidates {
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

// usedPullSecrets returns the registry secrets that something in the namespace refers to.
func (c *Client) usedPullSecrets() (map[string]bool, error) {
	used := map[string]bool{}
	add := func(references []corev1.LocalObjectReference) {
		for _, reference := range references {
			used[reference.Name] = true
		}
	}
	ctx, all := context.TODO(), metav1.ListOptions{}
	pods, err := c.clientset.CoreV1().Pods(c.namespace).List(ctx, all)
	if err != nil {
		return nil, err
	}
	for _, item := range pods.Items {
		add(item.Spec.ImagePullSecrets)
	}
	accounts, err := c.clientset.CoreV1().ServiceAccounts(c.namespace).List(ctx, all)
	if err != nil {
		return nil, err
	}
	for _, item := range accounts.Items {
		add(item.ImagePullSecrets)
	}
	deployments, err := c.clientset.AppsV1().Deployments(c.namespace).List(ctx, all)
	if err != nil {
		return nil, err
	}
	for _, item := range deployments.Items {
		add(item.Spec.Template.Spec.ImagePullSecrets)
	}
	statefulSets, err := c.clientset.AppsV1().StatefulSets(c.namespace).List(ctx, all)
	if err != nil {
		return nil, err
	}
	for _, item := range statefulSets.Items {
		add(item.Spec.Template.Spec.ImagePullSecrets)
	}
	daemonSets, err := c.clientset.AppsV1().DaemonSets(c.namespace).List(ctx, all)
	if err != nil {
		return nil, err
	}
	for _, item := range daemonSets.Items {
		add(item.Spec.Template.Spec.ImagePullSecrets)
	}
	jobs, err := c.clientset.BatchV1().Jobs(c.namespace).List(ctx, all)
	if err != nil {
		return nil, err
	}
	for _, item := range jobs.Items {
		add(item.Spec.Template.Spec.ImagePullSecrets)
	}
	cronJobs, err := c.clientset.BatchV1().CronJobs(c.namespace).List(ctx, all)
	if err != nil {
		return nil, err
	}
	for _, item := range cronJobs.Items {
		add(item.Spec.JobTemplate.Spec.Template.Spec.ImagePullSecrets)
	}
	return used, nil
}

func ignoreForbidden(err error) error {
	if k8serrors.IsForbidden(err) {
		return nil
	}
	return err
}
