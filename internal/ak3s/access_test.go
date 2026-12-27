package ak3s

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

type accessFixture struct {
	role        *accessRole
	binding     *accessBinding
	writes      int
	failBinding bool
}

func accessApp(t *testing.T) (*App, *fakeHost, *accessFixture) {
	t.Helper()
	a, h, _, _ := appFixture(t)
	h.s = managedSnapshot(t, oidcConfig(t))
	f := &accessFixture{}
	a.lookupRepository = func(context.Context, string) (repositoryInfo, error) {
		t.Fatal("unexpected GitHub request")
		return repositoryInfo{}, nil
	}
	a.Runner = runFunc(func(ctx context.Context, c Command) ([]byte, error) {
		args := c.Args
		if c.Name != K3sPath || !c.IsolatedEnv || !c.StdoutOnly || !slices.Equal(args[:4], []string{"kubectl", "--kubeconfig", KubeconfigPath, "--cache-dir"}) || args[4] == "" {
			t.Fatal("unsafe invocation", c)
		}
		args = args[6:]
		if args[0] == "--namespace" {
			if args[1] != "demo" {
				t.Fatal("wrong namespace", args)
			}
			args = args[2:]
		} else if !slices.Contains(args, "--all-namespaces") {
			t.Fatal("missing namespace", args)
		}
		switch args[0] {
		case "get":
			switch args[1] {
			case "role":
				if f.role == nil {
					return nil, nil
				}
				return json.Marshal(f.role)
			case "rolebinding":
				if f.binding == nil {
					return nil, nil
				}
				return json.Marshal(f.binding)
			case "rolebindings":
				if !slices.Contains(args, accessLabel+"=github") {
					t.Fatal(args)
				}
				return json.Marshal(map[string]any{"items": []*accessBinding{f.binding}})
			}
		case "create":
			f.writes++
			var kind struct{ Kind string }
			if err := json.Unmarshal(c.Input, &kind); err != nil {
				t.Fatal(err)
			}
			switch kind.Kind {
			case "Role":
				if f.role != nil {
					t.Fatal("replaced role")
				}
				if err := json.Unmarshal(c.Input, &f.role); err != nil {
					t.Fatal(err)
				}
				f.role.Metadata.Version = "1"
				return nil, nil
			case "RoleBinding":
				if f.failBinding {
					return nil, errors.New("write failed")
				}
				if f.binding != nil {
					t.Fatal("replaced binding")
				}
				if err := json.Unmarshal(c.Input, &f.binding); err != nil {
					t.Fatal(err)
				}
				f.binding.Metadata.Version = "2"
				return nil, nil
			}
		case "patch":
			if !slices.Equal(args, []string{"patch", "rolebinding", accessName, "--type=merge", "--patch-file=/dev/stdin"}) {
				t.Fatal(args)
			}
			var patch accessBinding
			if err := json.Unmarshal(c.Input, &patch); err != nil || patch.Metadata.Version != f.binding.Metadata.Version {
				t.Fatal("unprotected patch", err)
			}
			f.writes++
			f.binding.Subjects = patch.Subjects
			for key, v := range patch.Metadata.Annotations {
				if v == "" {
					delete(f.binding.Metadata.Annotations, key)
				} else {
					f.binding.Metadata.Annotations[key] = v
				}
			}
			f.binding.Metadata.Version += "1"
			return nil, nil
		}
		t.Fatal(args)
		return nil, nil
	})
	return a, h, f
}

func TestAccessLifecycle(t *testing.T) {
	a, h, f := accessApp(t)
	run := func(line string) {
		t.Helper()
		if err := a.Run(t.Context(), strings.Fields("access "+line)); err != nil {
			t.Fatal(line, err)
		}
	}
	run("grant 100001 --namespace demo --dry-run")
	if f.writes != 0 {
		t.Fatal("dry-run modified RBAC")
	}
	f.failBinding = true
	if a.Run(t.Context(), strings.Fields("access grant 100001 --namespace demo")) == nil || f.role == nil || f.binding != nil {
		t.Fatal("expected partial failure")
	}
	f.failBinding = false
	run("grant 100001 --namespace demo")
	writes := f.writes
	run("grant 100001 --namespace demo")
	if f.writes != writes || f.binding.Subjects[0].Name != "github:100001" {
		t.Fatal("not idempotent")
	}
	if a.Run(t.Context(), strings.Fields("access grant 100002 --namespace demo")) == nil || f.writes != writes {
		t.Fatal("shared namespace defaulted to yes")
	}
	a.lookupRepository = func(context.Context, string) (repositoryInfo, error) { return repositoryInfo{}, errors.New("private") }
	a.In = strings.NewReader("100002\ny\n")
	run("grant example-owner/web --namespace demo")
	if len(f.binding.Subjects) != 2 {
		t.Fatal("lost original grant")
	}
	a.lookupRepository = func(context.Context, string) (repositoryInfo, error) {
		t.Fatal("unexpected lookup")
		return repositoryInfo{}, nil
	}
	run("list")
	run("list --namespace demo")
	for _, want := range []string{"100001", "100002", "example-owner/web", "https://api.github.com/repos/example-owner/web", "gh api repos/example-owner/web", "[y/N]"} {
		if !strings.Contains(a.Out.(*bytes.Buffer).String(), want) {
			t.Fatal(want)
		}
	}
	h.s = managedSnapshot(t, testConfig(t)) // Revocation must still work after disabling OIDC.
	run("revoke 100002 --namespace demo --dry-run")
	if len(f.binding.Subjects) != 2 {
		t.Fatal("dry-run revoked access")
	}
	run("revoke EXAMPLE-OWNER/web --namespace demo")
	if len(f.binding.Subjects) != 1 || f.binding.Subjects[0].Name != "github:100001" || f.binding.Metadata.Annotations[repoAnnotation+"100002"] != "" {
		t.Fatal("wrong revocation")
	}
	run("revoke 100001 --namespace demo")
	if len(f.binding.Subjects) != 0 {
		t.Fatal("stale grant")
	}
}

func TestAccessRules(t *testing.T) {
	role := deploymentRole("demo")
	if role.Kind != "Role" || role.Metadata.Namespace != "demo" || len(role.Rules) != 3 {
		t.Fatal(role)
	}
	allowed := []map[string][]string{
		{"apiGroups": {"apps"}, "resources": {"deployments"}, "verbs": {"get", "list", "watch", "create", "patch", "update"}},
		{"apiGroups": {""}, "resources": {"configmaps", "services"}, "verbs": {"get", "create", "patch", "update"}},
		{"apiGroups": {"networking.k8s.io"}, "resources": {"ingresses"}, "verbs": {"get", "create", "patch", "update"}},
	}
	if !reflect.DeepEqual(role.Rules, allowed) {
		t.Fatal(role.Rules)
	}
}

func TestAccessLookupAndOwnership(t *testing.T) {
	a, _, f := accessApp(t)
	owner := int64(123455)
	a.lookupRepository = func(ctx context.Context, name string) (repositoryInfo, error) {
		info := repositoryInfo{FullName: name, ID: 100001}
		info.Owner.ID = owner
		return info, nil
	}
	args := strings.Fields("access grant example-owner/web --namespace demo")
	if a.Run(t.Context(), args) == nil || f.writes != 0 {
		t.Fatal("unexpected owner")
	}
	owner++
	if err := a.Run(t.Context(), args); err != nil {
		t.Fatal(err)
	}
	if f.binding.Metadata.Annotations[repoAnnotation+"100001"] != "example-owner/web" {
		t.Fatal("missing name")
	}
	f.role.Rules[1]["resources"] = []string{"secrets"}
	if a.Run(t.Context(), args) == nil {
		t.Fatal("accepted changed role")
	}
	f.binding.RoleRef.Kind = "ClusterRole"
	if a.Run(t.Context(), strings.Fields("access revoke 100001 --namespace demo")) == nil {
		t.Fatal("modified unmanaged binding")
	}
}

func TestAccessGuards(t *testing.T) {
	a, h, f := accessApp(t)
	for _, invalid := range []string{
		"access grant 1", "access grant --namespace demo", "access grant 0 --namespace demo",
		"access grant bad/../web --namespace demo", "access grant owner/.. --namespace demo",
		"access grant 1 --namespace BAD", "access revoke 1 --namespace demo x", "access list unexpected", "access change",
	} {
		if a.Run(t.Context(), strings.Fields(invalid)) == nil {
			t.Fatal(invalid)
		}
	}
	if h.inspections != 0 {
		t.Fatal("invalid input inspected host")
	}
	for _, mutate := range []func(*Snapshot){
		func(s *Snapshot) { s.Managed = false }, func(s *Snapshot) { s.Root = false }, func(s *Snapshot) { s.Role = "agent" },
		func(s *Snapshot) { s.State.PendingRestart = true }, func(s *Snapshot) { s.State.PendingUninstall = true },
		func(s *Snapshot) { s.Kubeconfig = false }, func(s *Snapshot) { s.State = nil }, func(s *Snapshot) { s.State.OIDCSHA256 = "" },
		func(s *Snapshot) { s.Problems = []string{"drop-in"} },
	} {
		h.s = managedSnapshot(t, oidcConfig(t))
		mutate(&h.s)
		if a.Run(t.Context(), strings.Fields("access grant 1 --namespace demo")) == nil || f.writes != 0 {
			t.Fatal("unsafe grant")
		}
	}
}
