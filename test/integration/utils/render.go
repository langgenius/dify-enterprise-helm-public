package utils

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/helm"
	"github.com/gruntwork-io/terratest/modules/k8s"
	"github.com/stretchr/testify/require"
	yamlv3 "gopkg.in/yaml.v3"
)

// RenderOptions configures a single `helm template` invocation.
type RenderOptions struct {
	// Release is the helm release name.
	Release string
	// Namespace, if set, scopes the render (-n) to that namespace.
	Namespace *Namespace
	// ValuesFiles are -f overlays applied left to right.
	ValuesFiles []string
	// SetValues are --set key=value overrides.
	SetValues map[string]string
	// TemplateFiles limits rendering to specific template paths (-s); nil
	// renders the whole chart.
	TemplateFiles []string
}

// Render runs `helm template` for the chart under test and returns the parsed
// documents.
func (h *Harness) Render(ro RenderOptions) Manifests {
	h.t.Helper()

	kubectlOpts := h.root
	if ro.Namespace != nil {
		kubectlOpts = ro.Namespace.options
	}
	opts := &helm.Options{
		KubectlOptions: kubectlOpts,
		ValuesFiles:    ro.ValuesFiles,
		SetValues:      ro.SetValues,
	}
	out := helm.RenderTemplateContext(h.t, h.ctx, opts, h.chartDir, ro.Release, ro.TemplateFiles)
	return splitManifest(h.t, out)
}

// Manifest is a single rendered Kubernetes document.
type Manifest struct {
	Kind string
	Name string
	Raw  string
}

// Manifests is a list of rendered documents with filtering helpers.
type Manifests []Manifest

// Kind returns only the documents matching the given kind.
func (m Manifests) Kind(kind string) Manifests {
	var out Manifests
	for _, d := range m {
		if d.Kind == kind {
			out = append(out, d)
		}
	}
	return out
}

// Names returns the metadata.name of each document.
func (m Manifests) Names() []string {
	names := make([]string, len(m))
	for i, d := range m {
		names[i] = d.Name
	}
	return names
}

// YAML re-joins the documents into a single multi-document manifest.
func (m Manifests) YAML() string {
	parts := make([]string, len(m))
	for i, d := range m {
		parts[i] = d.Raw
	}
	return strings.Join(parts, "\n---\n")
}

func splitManifest(t *testing.T, manifest string) Manifests {
	t.Helper()
	dec := yamlv3.NewDecoder(strings.NewReader(manifest))
	var docs Manifests
	for {
		var node yamlv3.Node
		err := dec.Decode(&node)
		if errors.Is(err, io.EOF) {
			break
		}
		require.NoError(t, err)

		var meta struct {
			Kind     string `yaml:"kind"`
			Metadata struct {
				Name string `yaml:"name"`
			} `yaml:"metadata"`
		}
		if node.Decode(&meta) != nil || meta.Kind == "" {
			continue
		}
		raw, err := yamlv3.Marshal(&node)
		require.NoError(t, err)
		docs = append(docs, Manifest{Kind: meta.Kind, Name: meta.Metadata.Name, Raw: string(raw)})
	}
	return docs
}

// Apply applies raw manifest YAML into the namespace.
func (ns *Namespace) Apply(yaml string) {
	ns.t.Helper()
	k8s.KubectlApplyFromStringContext(ns.t, ns.ctx, ns.options, yaml)
}

// ApplyManifests applies the given documents into the namespace, failing the
// test if there are none.
func (ns *Namespace) ApplyManifests(m Manifests) {
	ns.t.Helper()
	require.NotEmpty(ns.t, m, "no manifests to apply into %s", ns.name)
	ns.Apply(m.YAML())
}
