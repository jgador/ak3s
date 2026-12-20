package ak3s

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

const defaultHeadlampTokenDuration = "12h"

const headlampTokenUsage = `Usage: sudo ak3s headlamp-token [--edit] [--duration TIME]

Print a Headlamp login token. The default account has read-only access.
Paste the token into Headlamp's login page. Keep it private.
Uses only the local AK3S-managed server and does not save the token to a file.

Options:
  --edit           Use the editor account with access to Secrets and workload changes across namespaces
  --duration TIME  Requested token lifetime (default ` + defaultHeadlampTokenDuration + `)
`

func (a *App) headlampToken(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("headlamp-token", flag.ContinueOnError)
	f.SetOutput(a.Err)
	f.Usage = func() { io.WriteString(a.Err, headlampTokenUsage) }
	edit := f.Bool("edit", false, "use the editor account")
	duration := f.String("duration", defaultHeadlampTokenDuration, "requested token lifetime")
	if err := f.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if f.NArg() != 0 {
		return errors.New("headlamp-token does not accept positional arguments")
	}
	lifetime, err := time.ParseDuration(*duration)
	if err != nil || lifetime <= 0 {
		return errors.New("--duration must be a positive duration such as 30m or 2h")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	// Token creation does not depend on operator overrides or installation plans.
	c, err := LoadConfig(nil)
	if err != nil {
		return err
	}
	s, err := a.Host.Inspect(ctx, c)
	if err != nil {
		return fmt.Errorf("inspect local AK3S server; run sudo ak3s headlamp-token: %w", err)
	}
	if !s.Managed || !s.Existing || s.Role != "server" {
		return errors.New("headlamp-token requires an existing local AK3S-managed server")
	}
	if !s.Root {
		return errors.New("run sudo ak3s headlamp-token to access the local K3s kubeconfig")
	}
	if !s.ServiceActive || !s.Kubeconfig {
		return errors.New("headlamp-token requires active K3s and its local kubeconfig")
	}
	if s.State == nil || (s.State.Schema != 1 && s.State.Schema != 2) || s.State.Node.Role != "server" || s.State.PendingUninstall || s.State.PendingRestart {
		return errors.New("headlamp-token requires valid AK3S server state with no pending cluster operation")
	}
	account := "headlamp-viewer"
	if *edit {
		account = "headlamp-editor"
	}
	dir, err := os.MkdirTemp("", "ak3s-headlamp-token-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	output, err := a.Runner.Run(ctx, Command{
		Name: K3sPath,
		Args: []string{"kubectl", "--kubeconfig", KubeconfigPath, "--cache-dir", dir,
			"-n", "headlamp", "create", "token", account, "--duration=" + *duration, "--request-timeout=10s"},
		IsolatedEnv: true,
		StdoutOnly:  true,
	})
	if err != nil {
		return fmt.Errorf("create Headlamp token for %s (check that the AK3S platform is installed and up to date): %w", account, err)
	}
	token := strings.TrimSpace(string(output))
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return errors.New("invalid Headlamp token response (output suppressed)")
	}
	for _, part := range parts {
		if part == "" || strings.IndexFunc(part, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_')
		}) >= 0 {
			return errors.New("invalid Headlamp token response (output suppressed)")
		}
	}
	_, err = fmt.Fprintln(a.Out, token)
	return err
}
