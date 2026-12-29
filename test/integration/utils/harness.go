package utils

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/helm"
	"github.com/gruntwork-io/terratest/modules/k8s"
	"github.com/gruntwork-io/terratest/modules/random"
	"github.com/stretchr/testify/require"
)

// KeepEnv, when set to a non-empty value, skips namespace teardown so failures
// can be inspected (kubectl get secret -n <ns> ...).
const KeepEnv = "DIFY_IT_KEEP"

// Options configures a Harness.
type Options struct {
	// ChartDir is the path to the chart under test, relative to the calling
	// test package's working directory (e.g. "../../../charts/dify").
	ChartDir string
	// NamespacePrefix is prepended to every namespace this harness creates.
	NamespacePrefix string
	// BuildDeps runs `helm dependency build` on the chart during New.
	BuildDeps bool
}

// Harness owns the cluster-scoped setup shared by a suite's test cases.
type Harness struct {
	t        *testing.T
	ctx      context.Context
	chartDir string
	tmpDir   string
	prefix   string
	root     *k8s.KubectlOptions
}

// New verifies prerequisites (helm/kubectl on PATH, a reachable cluster),
// optionally builds chart dependencies, and returns a ready Harness.
func New(t *testing.T, opts Options) *Harness {
	t.Helper()

	for _, bin := range []string{"helm", "kubectl"} {
		_, err := exec.LookPath(bin)
		require.NoErrorf(t, err, "required tool %q not found in PATH", bin)
	}

	chartDir, err := filepath.Abs(opts.ChartDir)
	require.NoErrorf(t, err, "resolving chart dir %q", opts.ChartDir)

	ctx := t.Context()
	root := k8s.NewKubectlOptions("", "", "default")
	_, err = k8s.RunKubectlAndGetOutputContextE(t, ctx, root, "cluster-info")
	require.NoError(t, err, "kubectl is not pointed at a reachable cluster")

	prefix := opts.NamespacePrefix
	if prefix == "" {
		prefix = "it"
	}

	h := &Harness{
		t:        t,
		ctx:      ctx,
		chartDir: chartDir,
		tmpDir:   t.TempDir(),
		prefix:   prefix,
		root:     root,
	}

	if opts.BuildDeps {
		h.DependencyBuild()
	}
	return h
}

// T returns the harness's *testing.T.
func (h *Harness) T() *testing.T { return h.t }

// ChartDir returns the absolute path to the chart under test.
func (h *Harness) ChartDir() string { return h.chartDir }

// Root returns kubectl options bound to the default namespace.
func (h *Harness) Root() *k8s.KubectlOptions { return h.root }

// DependencyBuild runs `helm dependency build` on the chart under test.
func (h *Harness) DependencyBuild() {
	h.t.Helper()
	_, err := helm.RunHelmCommandAndGetOutputContextE(h.t, h.ctx, &helm.Options{}, "dependency", "build", h.chartDir)
	require.NoError(h.t, err, "helm dependency build failed")
}

// NewNamespace creates a uniquely-suffixed namespace for the given role and
// registers its teardown (unless KeepEnv is set).
func (h *Harness) NewNamespace(role string) *Namespace {
	h.t.Helper()
	name := strings.ToLower(h.prefix + "-" + role + "-" + random.UniqueId())
	ns := newNamespace(h.t, h.ctx, name)
	k8s.CreateNamespaceContext(h.t, h.ctx, ns.options, name)

	if os.Getenv(KeepEnv) == "" {
		h.t.Cleanup(func() { _ = k8s.DeleteNamespaceContextE(h.t, context.Background(), ns.options, name) })
	} else {
		h.t.Logf("%s set: leaving namespace %s around", KeepEnv, name)
	}
	return ns
}

// WriteFile writes content to a file in the harness temp dir and returns its
// absolute path. Handy for turning //go:embed values into helm ValuesFiles.
func (h *Harness) WriteFile(name, content string) string {
	h.t.Helper()
	path := filepath.Join(h.tmpDir, name)
	require.NoError(h.t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

// HelmReleaseConfig describes an idempotent operator/dependency install.
type HelmReleaseConfig struct {
	// CRD, if set, short-circuits the install when this CRD already exists.
	CRD string
	// Release / Chart / Namespace name the `helm upgrade --install`.
	Release   string
	Chart     string
	Namespace string
	// RepoName / RepoURL are added+updated before install when RepoURL is set.
	RepoName string
	RepoURL  string
	// SetValues are passed as --set key=value.
	SetValues map[string]string
	// Timeout defaults to "3m"; the install always uses --wait.
	Timeout string
}

// EnsureHelmRelease installs a helm release (typically a CRD-providing
// operator) if it is not already present, keyed off cfg.CRD when provided.
func (h *Harness) EnsureHelmRelease(cfg HelmReleaseConfig) {
	h.t.Helper()

	if cfg.CRD != "" {
		if _, err := k8s.RunKubectlAndGetOutputContextE(h.t, h.ctx, h.root, "get", "crd", cfg.CRD); err == nil {
			h.t.Logf("CRD %q already present, skipping install of %q", cfg.CRD, cfg.Release)
			return
		}
	}

	if cfg.RepoURL != "" {
		_, _ = helm.RunHelmCommandAndGetOutputContextE(h.t, h.ctx, &helm.Options{}, "repo", "add", cfg.RepoName, cfg.RepoURL)
		_, _ = helm.RunHelmCommandAndGetOutputContextE(h.t, h.ctx, &helm.Options{}, "repo", "update", cfg.RepoName)
	}

	timeout := cfg.Timeout
	if timeout == "" {
		timeout = "3m"
	}

	args := []string{
		"--install", cfg.Release, cfg.Chart,
		"-n", cfg.Namespace, "--create-namespace",
		"--wait", "--timeout", timeout,
	}
	for k, v := range cfg.SetValues {
		args = append(args, "--set", k+"="+v)
	}

	h.t.Logf("installing helm release %q (chart %q) into namespace %q", cfg.Release, cfg.Chart, cfg.Namespace)
	_, err := helm.RunHelmCommandAndGetOutputContextE(h.t, h.ctx, &helm.Options{}, "upgrade", args...)
	require.NoErrorf(h.t, err, "failed to install helm release %q", cfg.Release)
}
