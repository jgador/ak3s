package ak3s

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
)

const (
	rbacGroup        = "rbac.authorization.k8s.io"
	accessName       = "ak3s-github-deployer"
	accessLabel      = "ak3s.io/access"
	prefixAnnotation = "ak3s.io/username-prefix"
	repoAnnotation   = "ak3s.io/repository-"
)

type kubectlFunc func([]byte, ...string) ([]byte, error)
type accessGrant struct{ ID, Name, Namespace string }
type accessMeta struct {
	Name        string            `json:"name"`
	Namespace   string            `json:"namespace"`
	Version     string            `json:"resourceVersion,omitempty"`
	Labels      map[string]string `json:"labels"`
	Annotations map[string]string `json:"annotations,omitempty"`
}
type rbacSubject struct {
	Kind      string `json:"kind"`
	APIGroup  string `json:"apiGroup"`
	Name      string `json:"name"`
	Namespace string `json:"namespace,omitempty"`
}
type accessBinding struct {
	APIVersion string        `json:"apiVersion"`
	Kind       string        `json:"kind"`
	Metadata   accessMeta    `json:"metadata"`
	RoleRef    rbacSubject   `json:"roleRef"`
	Subjects   []rbacSubject `json:"subjects"`
}
type accessRole struct {
	APIVersion string                `json:"apiVersion"`
	Kind       string                `json:"kind"`
	Metadata   accessMeta            `json:"metadata"`
	Rules      []map[string][]string `json:"rules"`
}

func newAccessMeta(ns string) accessMeta {
	return accessMeta{Name: accessName, Namespace: ns, Labels: map[string]string{accessLabel: "github"}, Annotations: map[string]string{}}
}
func (m accessMeta) managed(ns string) bool {
	return m.Name == accessName && m.Namespace == ns && m.Version != "" && m.Labels[accessLabel] == "github"
}

func deploymentRole(ns string) accessRole {
	verbs := []string{"get", "create", "patch", "update"}
	return accessRole{rbacGroup + "/v1", "Role", newAccessMeta(ns), []map[string][]string{
		{"apiGroups": {"apps"}, "resources": {"deployments"}, "verbs": {"get", "list", "watch", "create", "patch", "update"}},
		{"apiGroups": {""}, "resources": {"configmaps", "services"}, "verbs": verbs},
		{"apiGroups": {"networking.k8s.io"}, "resources": {"ingresses"}, "verbs": verbs},
	}}
}

// Never bind users to an unrelated or broadened Role of the same name.
func checkAccessRole(run kubectlFunc, ns string) (bool, error) {
	raw, err := run(nil, "get", "role", accessName, "--ignore-not-found", "-o", "json")
	if err != nil {
		return false, fmt.Errorf("read deployment Role: %w", err)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return true, nil
	}
	var role accessRole
	if json.Unmarshal(raw, &role) != nil || role.Kind != "Role" || !role.Metadata.managed(ns) || !reflect.DeepEqual(role.Rules, deploymentRole(ns).Rules) {
		return false, errors.New("refusing to grant access through an unmanaged or modified deployment Role")
	}
	return false, nil
}

func createAccessRole(run kubectlFunc, ns string) error {
	raw, _ := json.Marshal(deploymentRole(ns))
	if _, err := run(raw, "create", "-f", "-"); err != nil {
		return fmt.Errorf("create deployment Role in %s (check that the namespace exists): %w", ns, err)
	}
	return nil
}

func readBinding(run kubectlFunc, ns string) (accessBinding, error) {
	b := accessBinding{APIVersion: rbacGroup + "/v1", Kind: "RoleBinding", Metadata: newAccessMeta(ns), RoleRef: rbacSubject{Kind: "Role", Name: accessName, APIGroup: rbacGroup}}
	raw, err := run(nil, "get", "rolebinding", accessName, "--ignore-not-found", "-o", "json")
	if err != nil {
		return b, fmt.Errorf("read deployment RoleBinding: %w", err)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return b, nil
	}
	var existing accessBinding
	if json.Unmarshal(raw, &existing) != nil || !existing.Metadata.managed(ns) || existing.Kind != b.Kind || existing.RoleRef != b.RoleRef {
		return b, errors.New("refusing to modify an unmanaged or conflicting RoleBinding")
	}
	return existing, nil
}

func readGrants(run kubectlFunc, ns string) ([]accessGrant, error) {
	args := []string{"get", "rolebindings", "-l", accessLabel + "=github", "-o", "json"}
	if ns == "" {
		args = append(args, "--all-namespaces")
	}
	raw, err := run(nil, args...)
	if err != nil {
		return nil, fmt.Errorf("list repository grants: %w", err)
	}
	var list struct {
		Items []accessBinding `json:"items"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, errors.New("invalid RoleBinding list")
	}
	var all []accessGrant
	for _, b := range list.Items {
		if b.Metadata.Name != accessName {
			continue
		}
		if !b.Metadata.managed(b.Metadata.Namespace) || b.RoleRef != (rbacSubject{Kind: "Role", Name: accessName, APIGroup: rbacGroup}) {
			return nil, errors.New("invalid managed RoleBinding")
		}
		grants, err := b.grants()
		if err != nil {
			return nil, err
		}
		all = append(all, grants...)
	}
	return all, nil
}

func (b accessBinding) grants() ([]accessGrant, error) {
	prefix := b.Metadata.Annotations[prefixAnnotation]
	if b.Metadata.Version != "" && prefix == "" {
		return nil, errors.New("managed RoleBinding is missing the identity prefix")
	}
	seen := map[string]bool{}
	var grants []accessGrant
	for _, subject := range b.Subjects {
		id, ok := strings.CutPrefix(subject.Name, prefix)
		name := b.Metadata.Annotations[repoAnnotation+id]
		if !ok || !repositoryID.MatchString(id) || seen[id] || subject.Kind != "User" || subject.APIGroup != rbacGroup || subject.Namespace != "" || (name != "" && !validRepoName(name)) {
			return nil, errors.New("invalid subject or repository in managed RoleBinding")
		}
		seen[id] = true
		grants = append(grants, accessGrant{id, name, b.Metadata.Namespace})
	}
	return grants, nil
}

// A single subject list per namespace makes confirmation and concurrent grants
// safe. Patch with the observed version so a concurrent writer causes a conflict.
func (b accessBinding) save(run kubectlFunc, id, name string) error {
	key := repoAnnotation + id
	if b.Metadata.Version == "" {
		if name != "" {
			b.Metadata.Annotations[key] = name
		}
		raw, _ := json.Marshal(b)
		if _, err := run(raw, "create", "-f", "-"); err != nil {
			return fmt.Errorf("create deployment RoleBinding: %w", err)
		}
		return nil
	}
	var label *string
	if name != "" {
		label = &name
	}
	patch, _ := json.Marshal(map[string]any{
		"metadata": map[string]any{"resourceVersion": b.Metadata.Version, "annotations": map[string]any{
			prefixAnnotation: b.Metadata.Annotations[prefixAnnotation], key: label,
		}},
		"subjects": b.Subjects,
	})
	if _, err := run(patch, "patch", "rolebinding", accessName, "--type=merge", "--patch-file=/dev/stdin"); err != nil {
		return fmt.Errorf("update deployment RoleBinding (check for concurrent changes and retry): %w", err)
	}
	return nil
}
