package ak3s

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"reflect"
	"strings"
	"testing"
)

const githubOIDC = `oidc:
  issuer_url: https://token.actions.githubusercontent.com
  client_id: test-cluster
  username_claim: repository_id
  username_prefix: "github:"
  required_claims:
    run_attempt: "1"
    repository_owner_id: "123456"
    actor_id: "123456"
`

func oidcConfig(t *testing.T) Config {
	t.Helper()
	c, err := LoadConfig([]byte("platform: false\n" + githubOIDC))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestOIDCValidation(t *testing.T) {
	for _, v := range []string{"{}", "false", "{required_claims: []}", "{required_claims: null}"} {
		if _, err := LoadConfig([]byte("oidc: " + v)); err == nil {
			t.Errorf("accepted %s", v)
		}
	}
	for _, tt := range [][2]string{
		{"https://token.actions.githubusercontent.com", "http://example.org"},
		{"https://token.actions.githubusercontent.com", "https:///missing"},
		{"https://token.actions.githubusercontent.com", "https://bad..example.org"},
		{"https://token.actions.githubusercontent.com", "https://example.org:65536"},
		{"https://token.actions.githubusercontent.com", "https://user@example.org/path"},
		{"https://token.actions.githubusercontent.com", "https://example.org/path?foo"},
		{"https://token.actions.githubusercontent.com", "https://example.org/path#foo"},
		{"https://token.actions.githubusercontent.com", "https://kubernetes.default.svc.cluster.local"},
		{"test-cluster", `""`}, {"test-cluster", "123"}, {"test-cluster", `"bad\nline"`},
		{"repository_id", "a=b"}, {"repository_id", `""`},
		{`"github:"`, `"system:node:"`}, {`"github:"`, `"-"`}, {`"github:"`, `""`},
		{`"1"`, "1"}, {`"1"`, "false"}, {`"1"`, `"one\ntwo"`}, {`"1"`, `" "`},
		{"run_attempt", "a=b"}, {"run_attempt", "actor_id"}, {"username_claim", "username_clam"},
		{"required_claims:", "unrestricted:"},
	} {
		if _, err := LoadConfig([]byte(strings.Replace(githubOIDC, tt[0], tt[1], 1))); err == nil {
			t.Errorf("accepted %v", tt)
		}
	}
	c := oidcConfig(t)
	c.Node = NodeConfig{Role: "agent", Join: true, TokenFile: "/tmp/example", Datastore: "sqlite", ServerCount: 1}
	c.KubernetesAPIEndpoint = "api.example.com"
	if c.Validate() == nil {
		t.Fatal("OIDC on agent")
	}
	if b, _ := K3sConfig(c, ""); bytes.Contains(b, []byte(apiArgsKey)) {
		t.Fatal("agent rendered API args")
	}
	c = oidcConfig(t)
	c.OIDC.IssuerURL = "https://id.example.org:8443/tenant"
	c.OIDC.UsernameClaim = "sub"
	c.OIDC.RequiredClaims = nil
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestOIDCRenderAndLifecycle(t *testing.T) {
	c := oidcConfig(t)
	base := c
	base.OIDC = nil
	s := managedSnapshot(t, base)
	pins := testPins(t)
	if bytes.Contains(s.Files[ConfigPath], []byte(apiArgsKey)) {
		t.Fatal("unexpected default OIDC")
	}
	if p, err := BuildPlan(base, pins, s, "apply"); err != nil || p.Restart {
		t.Fatal("changed existing installation", err)
	}
	p, err := BuildPlan(c, pins, s, "apply")
	if err != nil || !p.Restart || !p.RunInstaller {
		t.Fatal("enable", err)
	}
	cfg, err := mapping(p.Files[ConfigPath])
	if err != nil {
		t.Fatal(err)
	}
	want := []any{
		"oidc-issuer-url=https://token.actions.githubusercontent.com",
		"oidc-client-id=test-cluster", "oidc-username-claim=repository_id", "oidc-username-prefix=github:",
		"oidc-required-claim=actor_id=123456", "oidc-required-claim=repository_owner_id=123456",
		"oidc-required-claim=run_attempt=1",
	}
	if !reflect.DeepEqual(cfg[apiArgsKey], want) {
		t.Fatal(cfg[apiArgsKey])
	}
	if bytes.Contains(p.StateJSON(), []byte("test-cluster")) || strings.Contains(c.displayOverrides, "123456") {
		t.Fatal("claims in checkpoint or dashboard")
	}
	if _, err := BuildPlan(c, pins, snapshotWithConfigForTest(s, p.Files[ConfigPath]), "apply"); err == nil {
		t.Fatal("adopted unowned OIDC")
	}
	s = managedSnapshot(t, c)
	for i := 0; i < 10; i++ {
		p, err = BuildPlan(c, pins, s, "apply")
		if err != nil || p.Restart || p.RunInstaller {
			t.Fatal("unchanged config", err)
		}
	}
	changed := oidcConfig(t)
	changed.OIDC.ClientID = "new-audience"
	for _, next := range []Config{base, changed} {
		p, err = BuildPlan(next, pins, s, "apply")
		if err != nil || !p.Restart || bytes.Contains(p.Files[ConfigPath], []byte(apiArgsKey)) != (next.OIDC != nil) {
			t.Fatal("change or removal failed", err)
		}
	}
	for _, bad := range [][]byte{
		nil, bytes.Replace(s.Files[ConfigPath], []byte("test-cluster"), []byte("external"), 1),
		bytes.Replace(s.Files[ConfigPath], []byte(apiArgsKey+":"), []byte(apiArgsKey+":\n    - other=true"), 1),
		[]byte(apiArgsKey + ": [other=true]"), []byte(apiArgsKey + ": []"), []byte(apiArgsKey + ": invalid"),
	} {
		if _, err := BuildPlan(base, pins, snapshotWithConfigForTest(s, bad), "apply"); err == nil {
			t.Fatal("unmanaged arguments accepted")
		}
	}
	s.K3sVersion = "v1.36.5+k3s1"
	s.State.K3sVersion = s.K3sVersion
	if p, err := BuildPlan(c, pins, s, "upgrade"); err != nil || !p.Restart || !p.InstallBinary {
		t.Fatal(err)
	}
}

func snapshotWithConfigForTest(s Snapshot, b []byte) Snapshot {
	s.Files = map[string][]byte{ConfigPath: b}
	return s
}

func TestOIDCRetryCheckpoints(t *testing.T) {
	on := oidcConfig(t)
	off := on
	off.OIDC = nil
	changed := oidcConfig(t)
	changed.OIDC.RequiredClaims["ref"] = "refs/heads/main"
	for _, step := range [][2]Config{{off, on}, {on, changed}, {on, off}} {
		for _, failure := range []string{ConfigPath, "sysctl"} {
			s := managedSnapshot(t, step[0])
			p, b := installerFixture(t, step[1], s, "apply")
			stop := errors.New("simulated interruption")
			write := func(path string, data []byte, _ fs.FileMode) error {
				if path == failure {
					return stop
				}
				s.Files[path] = data
				return nil
			}
			runner := runFunc(func(_ context.Context, cmd Command) ([]byte, error) {
				if cmd.Name == failure {
					return nil, stop
				}
				return nil, nil
			})
			if err := reconcile(context.Background(), p, b, runner, write, nil); !errors.Is(err, stop) {
				t.Fatal(err)
			}
			s.State = nil
			if err := json.Unmarshal(s.Files[StatePath], &s.State); err != nil {
				t.Fatal(err)
			}
			if p, err := BuildPlan(step[1], p.Pins, s, "apply"); err != nil || !p.Restart {
				t.Fatal("failed to retry", failure, err)
			}
		}
	}
}
