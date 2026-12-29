package externalsecret

import (
	"bytes"
	_ "embed"
	"testing"
	"text/template"
	"time"

	utils "github.com/langgenius/dify-helm/test/integration/utils"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	sigsyaml "sigs.k8s.io/yaml"
)

//go:embed values.common.yaml
var commonValuesYAML string

//go:embed secretstore.tmpl.yaml
var secretStoreTmpl string

const (
	releaseName  = "dify-it"
	fullname     = releaseName // Chart.Name "dify" is contained in the release name
	keystoreName = "dify"
	remoteKey    = "dify"
	secretStore  = "dify-it-external-secret-store"
	readerSA     = "dify-it-external-secret-reader"
	syncTimeout  = 120 * time.Second

	chartDir = "../../../charts/dify"
)

type suite struct {
	h      *utils.Harness
	common string
	plain  *utils.Namespace
	ext    *utils.Namespace
}

func newSuite(t *testing.T) *suite {
	h := utils.New(t, utils.Options{
		ChartDir:        chartDir,
		NamespacePrefix: "dify-es-it",
		BuildDeps:       true,
	})
	h.EnsureHelmRelease(utils.HelmReleaseConfig{
		CRD:       "externalsecrets.external-secrets.io",
		Release:   "external-secrets",
		Chart:     "external-secrets/external-secrets",
		Namespace: "external-secrets",
		RepoName:  "external-secrets",
		RepoURL:   "https://charts.external-secrets.io",
		SetValues: map[string]string{"installCRDs": "true"},
	})
	return &suite{
		h:      h,
		common: h.WriteFile("values.common.yaml", commonValuesYAML),
		plain:  h.NewNamespace("plain"),
		ext:    h.NewNamespace("ext"),
	}
}

// extSetValues are the ExternalSecret-mode toggles (no literal secrets -- those
// come from the keystore via the SecretStore extract).
func extSetValues() map[string]string {
	return map[string]string{
		"global.externalSecret.enabled":             "true",
		"global.externalSecret.secretStoreRef.name": secretStore,
		"global.externalSecret.remoteKey":           remoteKey,
	}
}

// RenderPlain renders the chart with plain-Secret values and applies only the
// rendered Secret documents into the plain namespace.
func (s *suite) RenderPlain(secrets Secrets) *utils.Namespace {
	m := s.h.Render(utils.RenderOptions{
		Release:     releaseName,
		Namespace:   s.plain,
		ValuesFiles: []string{s.common},
		SetValues:   secrets.PlainSetValues(),
	})
	s.plain.ApplyManifests(m.Kind("Secret"))
	return s.plain
}

// RenderExternal applies the keystore + SecretStore + RBAC, renders the chart
// with ExternalSecret values, applies only the ExternalSecret documents, and
// waits for every one to sync.
func (s *suite) RenderExternal(secrets Secrets) *utils.Namespace {
	s.applyKeystore(secrets)
	m := s.h.Render(utils.RenderOptions{
		Release:     releaseName,
		Namespace:   s.ext,
		ValuesFiles: []string{s.common},
		SetValues:   extSetValues(),
	})
	es := m.Kind("ExternalSecret")
	s.ext.ApplyManifests(es)
	for _, name := range es.Names() {
		s.ext.WaitForCondition("externalsecret", name, "Ready", syncTimeout)
	}
	return s.ext
}

// RenderPlainTemplate renders + applies a single template file into the plain
// namespace with extra overrides, using a distinct release name.
func (s *suite) RenderPlainTemplate(release, templateFile string, secrets Secrets, extra map[string]string) *utils.Namespace {
	m := s.h.Render(utils.RenderOptions{
		Release:       release,
		Namespace:     s.plain,
		ValuesFiles:   []string{s.common},
		SetValues:     merge(secrets.PlainSetValues(), extra),
		TemplateFiles: []string{templateFile},
	})
	s.plain.ApplyManifests(m)
	return s.plain
}

// RenderExternalTemplate renders + applies a single ExternalSecret template
// file into the ext namespace and waits for the named secret to sync.
func (s *suite) RenderExternalTemplate(release, templateFile, secretName string, extra map[string]string) *utils.Namespace {
	m := s.h.Render(utils.RenderOptions{
		Release:       release,
		Namespace:     s.ext,
		ValuesFiles:   []string{s.common},
		SetValues:     merge(extSetValues(), extra),
		TemplateFiles: []string{templateFile},
	})
	s.ext.ApplyManifests(m)
	s.ext.WaitForCondition("externalsecret", secretName, "Ready", syncTimeout)
	return s.ext
}

// applyKeystore lays down the SecretStore/RBAC and the "dify" keystore Secret
// that the external-secrets operator extracts from.
func (s *suite) applyKeystore(secrets Secrets) {
	t := s.h.T()

	tmpl := template.Must(template.New("secretstore").Parse(secretStoreTmpl))
	var buf bytes.Buffer
	require.NoError(t, tmpl.Execute(&buf, map[string]string{
		"Namespace":  s.ext.Name(),
		"ReaderName": readerSA,
		"StoreName":  secretStore,
	}))
	s.ext.Apply(buf.String())

	keystore := corev1.Secret{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Secret"},
		ObjectMeta: metav1.ObjectMeta{Name: keystoreName, Namespace: s.ext.Name()},
		Type:       corev1.SecretTypeOpaque,
		StringData: secrets.Keystore(),
	}
	b, err := sigsyaml.Marshal(keystore)
	require.NoError(t, err)
	s.ext.Apply(string(b))
}

func merge(base, extra map[string]string) map[string]string {
	out := make(map[string]string, len(base)+len(extra))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}
