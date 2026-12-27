package ak3s

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

const accessUsage = `Usage: sudo ak3s access grant OWNER/REPO|ID --namespace NAME [--dry-run]
       sudo ak3s access list [--namespace NAME]
       sudo ak3s access revoke OWNER/REPO|ID --namespace NAME [--dry-run]

Uses the local server's administrator kubeconfig and existing namespaces.
Grant looks up public names on GitHub. Use the numeric ID for offline grants.
List and revoke use the stored grants and never contact GitHub.
`

const githubIssuer = "https://token.actions.githubusercontent.com"

var (
	repositoryID   = regexp.MustCompile(`^[1-9][0-9]{0,18}$`)
	repositoryName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]{0,38}/[a-zA-Z0-9_.-]{1,100}$`)
)

func validRepoName(name string) bool {
	return repositoryName.MatchString(name) && !strings.HasSuffix(name, "/.") && !strings.HasSuffix(name, "/..")
}

type repositoryInfo struct {
	ID       int64  `json:"id"`
	FullName string `json:"full_name"`
	Owner    struct {
		ID int64 `json:"id"`
	} `json:"owner"`
}

func lookupRepository(ctx context.Context, name string) (repositoryInfo, error) {
	var repo repositoryInfo
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/"+name, nil)
	if err != nil {
		return repo, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return repo, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return repo, fmt.Errorf("GitHub returned HTTP %d", resp.StatusCode)
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&repo)
	return repo, err
}

// Grant against the installed identity mapping, independent of unapplied overrides.
func githubMapping(s Snapshot) (prefix, owner string, err error) {
	cfg, err := mapping(s.Files[ConfigPath])
	if err != nil {
		return "", "", err
	}
	args, _, err := managedAPIArgs(cfg, s.State)
	if err != nil {
		return "", "", err
	}
	var issuer, claim string
	for _, arg := range args {
		key, v, _ := strings.Cut(arg, "=")
		switch key {
		case "oidc-issuer-url":
			issuer = v
		case "oidc-username-claim":
			claim = v
		case "oidc-username-prefix":
			prefix = v
		case "oidc-required-claim":
			if value, ok := strings.CutPrefix(v, "repository_owner_id="); ok {
				owner = value
			}
		}
	}
	if issuer != githubIssuer || claim != "repository_id" || prefix == "" || !repositoryID.MatchString(owner) {
		return "", "", errors.New("apply GitHub OIDC with username_claim repository_id and a numeric repository_owner_id claim before granting access")
	}
	return prefix, owner, nil
}

func (a *App) resolveID(ctx context.Context, input *bufio.Scanner, name, owner string) (string, error) {
	repo, err := a.lookupRepository(ctx, name)
	if err == nil {
		if repo.ID <= 0 || !strings.EqualFold(repo.FullName, name) || strconv.FormatInt(repo.Owner.ID, 10) != owner {
			return "", errors.New("GitHub repository name or owner does not match the configured owner. Verify the repository before granting access")
		}
		return strconv.FormatInt(repo.ID, 10), nil
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	fmt.Fprintf(a.Err, `Unable to resolve %s. For a public repository read the top-level "id" at
https://api.github.com/repos/%s
For a private repository run this on your authenticated workstation:
  gh api repos/%s --jq '.id'
Verify the name and ID yourself. Kubernetes authorizes the ID.
Enter GitHub repository ID: `, name, name, name)
	if !input.Scan() || !repositoryID.MatchString(strings.TrimSpace(input.Text())) {
		return "", errors.New("a verified numeric repository ID is required")
	}
	return strings.TrimSpace(input.Text()), nil
}

func (a *App) access(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		_, err := io.WriteString(a.Out, accessUsage)
		return err
	}
	op, args := args[0], args[1:]
	if op != "grant" && op != "list" && op != "revoke" {
		return errors.New("expected access grant, list or revoke")
	}
	f := flag.NewFlagSet("access "+op, flag.ContinueOnError)
	f.SetOutput(a.Err)
	f.Usage = func() { io.WriteString(a.Err, accessUsage) }
	ns := f.String("namespace", "", "application namespace")
	var repo string
	var dry bool
	if op != "list" {
		f.BoolVar(&dry, "dry-run", false, "preview without writing")
		if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
			repo, args = args[0], args[1:]
		}
	}
	if err := f.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if f.NArg() == 1 && op != "list" && repo == "" {
		repo = f.Arg(0)
	} else if f.NArg() != 0 {
		return errors.New("unexpected access arguments")
	}
	if (*ns != "" || op != "list") && !labelRE.MatchString(*ns) {
		return errors.New("provide --namespace with a valid namespace name")
	}
	if op != "list" && !validRepoName(repo) && !repositoryID.MatchString(repo) {
		return errors.New("expected OWNER/REPO or a positive numeric repository ID")
	}

	s, err := a.Host.Inspect(ctx, Config{Node: NodeConfig{Role: "server"}})
	if err != nil {
		return err
	}
	if !s.Root || !s.Managed || !s.Existing || s.Role != "server" || !s.ServiceActive || !s.Kubeconfig ||
		s.State == nil || s.State.Schema != 2 || s.State.Node.Role != "server" || s.State.PendingRestart || s.State.PendingUninstall || len(s.Problems) > 0 {
		return errors.New("run sudo ak3s access on an active AK3S-managed server with a completed installation and local kubeconfig")
	}
	dir, err := os.MkdirTemp("", "ak3s-access-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	run := func(input []byte, args ...string) ([]byte, error) {
		flags := []string{"kubectl", "--kubeconfig", KubeconfigPath, "--cache-dir", dir, "--request-timeout=30s"}
		if *ns != "" {
			flags = append(flags, "--namespace", *ns)
		}
		return a.Runner.Run(ctx, Command{Name: K3sPath, Args: append(flags, args...), Input: input, IsolatedEnv: true, StdoutOnly: true})
	}
	if op == "list" {
		return a.listAccess(run, *ns)
	}
	binding, err := readBinding(run, *ns)
	if err != nil {
		return err
	}
	grants, err := binding.grants()
	if err != nil {
		return err
	}
	if op == "revoke" {
		return a.revokeAccess(run, binding, grants, repo, dry)
	}
	return a.grantAccess(ctx, s, run, binding, grants, repo, dry)
}

func (a *App) listAccess(run kubectlFunc, ns string) error {
	grants, err := readGrants(run, ns)
	if err != nil {
		return err
	}
	slices.SortFunc(grants, func(x, y accessGrant) int { return strings.Compare(x.Namespace+"/"+x.ID, y.Namespace+"/"+y.ID) })
	w := tabwriter.NewWriter(a.Out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "REPOSITORY\tREPOSITORY ID\tNAMESPACE")
	for _, g := range grants {
		name := g.Name
		if name == "" {
			name = "-"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\n", name, g.ID, g.Namespace)
	}
	return w.Flush()
}

func (a *App) revokeAccess(run kubectlFunc, binding accessBinding, grants []accessGrant, repo string, dry bool) error {
	ns := binding.Metadata.Namespace
	for i, g := range grants {
		if g.ID == repo || strings.EqualFold(g.Name, repo) {
			fmt.Fprintf(a.Out, "Revoke repository ID %s in %s\n", g.ID, ns)
			if dry {
				return nil
			}
			binding.Subjects = slices.Delete(binding.Subjects, i, i+1)
			return binding.save(run, g.ID, "")
		}
	}
	return errors.New("no matching managed grant in this namespace. Use access list to check the stored name or ID")
}

func (a *App) grantAccess(ctx context.Context, s Snapshot, run kubectlFunc, binding accessBinding, grants []accessGrant, repo string, dry bool) error {
	ns := binding.Metadata.Namespace
	in := a.In
	if in == nil {
		in = strings.NewReader("")
	}
	input := bufio.NewScanner(in)
	prefix, owner, err := githubMapping(s)
	if err != nil {
		return err
	}
	if len(grants) > 0 && binding.Metadata.Annotations[prefixAnnotation] != prefix {
		return errors.New("username prefix changed. Revoke the old grants first")
	}
	id, name := repo, ""
	if validRepoName(repo) {
		name = repo
		id, err = a.resolveID(ctx, input, name, owner)
		if err != nil {
			return err
		}
	}
	var existing *accessGrant
	for _, g := range grants {
		if g.ID == id {
			existing = &g
		} else if name != "" && strings.EqualFold(g.Name, name) {
			return errors.New("this name is already bound to a different ID. Review access list and revoke the previous ID first")
		}
	}
	createRole, err := checkAccessRole(run, ns)
	if err != nil {
		return err
	}
	if createRole && len(grants) > 0 {
		return errors.New("managed Role missing for existing grants. Review and revoke stale grants before restoring access")
	}
	if existing != nil {
		if name != "" && !strings.EqualFold(existing.Name, name) {
			fmt.Fprintf(a.Out, "Record repository name %s for existing ID %s in %s\n", name, id, ns)
			if !dry {
				return binding.save(run, id, name)
			}
			return nil
		}
		fmt.Fprintf(a.Out, "Repository ID %s already has access to %s\n", id, ns)
		return nil
	}
	fmt.Fprintf(a.Out, "Grant %s%s in %s\n", prefix, id, ns)
	if len(grants) > 0 {
		fmt.Fprintf(a.Err, "Warning: repositories sharing %s can change each other's application resources.\n", ns)
		if !dry {
			fmt.Fprint(a.Err, "Continue? [y/N] ")
			if !input.Scan() || !strings.EqualFold(strings.TrimSpace(input.Text()), "y") {
				return errors.New("grant cancelled")
			}
		}
	}
	if dry {
		fmt.Fprintln(a.Out, "Dry-run complete. No RBAC changes.")
		return nil
	}
	if createRole {
		if err := createAccessRole(run, ns); err != nil {
			return err
		}
	}
	binding.Metadata.Annotations[prefixAnnotation] = prefix
	binding.Subjects = append(binding.Subjects, rbacSubject{Kind: "User", APIGroup: rbacGroup, Name: prefix + id})
	return binding.save(run, id, name)
}
