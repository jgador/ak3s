package ak3s

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const apiArgsKey = "kube-apiserver-arg"

// OIDCConfig maps a single issuer's signed string claims to Kubernetes users.
type OIDCConfig struct {
	IssuerURL      string            `yaml:"issuer_url"`
	ClientID       string            `yaml:"client_id"`
	UsernameClaim  string            `yaml:"username_claim"`
	UsernamePrefix string            `yaml:"username_prefix"`
	RequiredClaims map[string]string `yaml:"required_claims,omitempty"`
}

// Check before typed YAML decoding, which otherwise converts numbers and
// booleans into strings. Kubernetes compares required claims as exact strings.
func checkOIDCTypes(raw any) error {
	if raw == nil {
		return nil
	}
	fields, ok := raw.(map[string]any)
	if !ok {
		return errors.New("oidc must be a mapping")
	}
	for key, value := range fields {
		if key == "required_claims" {
			claims, ok := value.(map[string]any)
			if !ok {
				return errors.New("oidc.required_claims must be a mapping")
			}
			for _, claim := range claims {
				if _, ok := claim.(string); !ok {
					return errors.New("oidc.required_claims values must be strings. Quote numeric IDs and run_attempt")
				}
			}
		} else if _, ok := value.(string); !ok {
			return fmt.Errorf("oidc.%s must be a string", key)
		}
	}
	return nil
}

var claimName = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.:/-]*$`)

func oidcString(s string) bool {
	return s != "" && strings.TrimSpace(s) == s && strings.IndexFunc(s, unicode.IsControl) < 0
}

func (o OIDCConfig) validate() error {
	u, err := url.Parse(o.IssuerURL)
	if err != nil || !strings.HasPrefix(o.IssuerURL, "https://") || u.Hostname() == "" ||
		u.User != nil || strings.ContainsAny(o.IssuerURL, "?#") || strings.HasSuffix(u.Host, ":") ||
		strings.IndexFunc(o.IssuerURL, unicode.IsSpace) >= 0 || !oidcString(o.IssuerURL) {
		return errors.New("oidc.issuer_url must be an HTTPS issuer URL without credentials, query or fragment")
	}
	if net.ParseIP(u.Hostname()) == nil && !endpoint(strings.ToLower(u.Hostname())) {
		return errors.New("invalid oidc.issuer_url hostname")
	}
	if u.Port() != "" {
		if port, err := strconv.ParseUint(u.Port(), 10, 16); err != nil || port == 0 {
			return errors.New("invalid oidc.issuer_url port")
		}
	}
	if o.IssuerURL == "https://kubernetes.default.svc.cluster.local" {
		return errors.New("oidc.issuer_url must differ from the K3s service account issuer")
	}
	if !oidcString(o.ClientID) {
		return errors.New("oidc.client_id must specify a nonempty audience")
	}
	if !claimName.MatchString(o.UsernameClaim) {
		return errors.New("invalid oidc.username_claim")
	}
	prefix := o.UsernamePrefix
	if !oidcString(prefix) || prefix == "-" || strings.IndexFunc(prefix, unicode.IsSpace) >= 0 ||
		strings.HasPrefix(prefix, "system:") || strings.HasPrefix("system:", prefix) {
		return errors.New("oidc.username_prefix must be a distinct, nonempty prefix outside system:")
	}
	for key, value := range o.RequiredClaims {
		if !claimName.MatchString(key) || !oidcString(value) {
			return errors.New("oidc.required_claims requires valid claim names and nonempty string values")
		}
	}
	return nil
}

func (o *OIDCConfig) arguments() []string {
	if o == nil {
		return nil
	}
	args := []string{
		"oidc-issuer-url=" + o.IssuerURL,
		"oidc-client-id=" + o.ClientID,
		"oidc-username-claim=" + o.UsernameClaim,
		"oidc-username-prefix=" + o.UsernamePrefix,
	}
	for k, v := range o.RequiredClaims {
		args = append(args, "oidc-required-claim="+k+"="+v)
	}
	slices.Sort(args[4:])
	return args
}

func argsFingerprint(args []string) string {
	if len(args) == 0 {
		return ""
	}
	raw, _ := json.Marshal(args)
	return fingerprint(raw)
}

// Only trust the precise argument list that AK3S recorded, even if an
// externally supplied list would be identical to the new desired settings.
func managedAPIArgs(config map[string]any, state *State) ([]string, string, error) {
	var args []string
	unmanaged := errors.New("unmanaged K3s setting \"kube-apiserver-arg\" or missing managed arguments. Restore the last managed configuration before continuing")
	if raw, ok := config[apiArgsKey]; ok {
		items, ok := raw.([]any)
		if !ok || len(items) == 0 {
			return nil, "", unmanaged
		}
		for _, item := range items {
			arg, ok := item.(string)
			if !ok {
				return nil, "", unmanaged
			}
			args = append(args, arg)
		}
	}
	sum := argsFingerprint(args)
	if state == nil || state.Schema != 2 || state.Node.Role != "server" {
		if sum != "" {
			return nil, "", unmanaged
		}
	} else if sum != state.OIDCSHA256 && !(state.PendingRestart && state.PreviousOIDCSHA256 != nil && sum == *state.PreviousOIDCSHA256) {
		return nil, "", unmanaged
	}
	return args, sum, nil
}
