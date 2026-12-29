package utils

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/gruntwork-io/terratest/modules/k8s"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Namespace is a thin handle over a kubectl context scoped to one namespace.
type Namespace struct {
	t       *testing.T
	ctx     context.Context
	name    string
	options *k8s.KubectlOptions
}

func newNamespace(t *testing.T, ctx context.Context, name string) *Namespace {
	return &Namespace{t: t, ctx: ctx, name: name, options: k8s.NewKubectlOptions("", "", name)}
}

// Name returns the namespace name.
func (ns *Namespace) Name() string { return ns.name }

// Options returns the kubectl options bound to this namespace.
func (ns *Namespace) Options() *k8s.KubectlOptions { return ns.options }

// -----------------------------------------------------------------------------
// Declarative selector API: select a resource -> select a field -> assert.
// -----------------------------------------------------------------------------

// Secret selects a Secret and reads its base64-decoded data, failing the test
// if the Secret does not exist.
func (ns *Namespace) Secret(name string) *KV {
	ns.t.Helper()
	sec := k8s.GetSecretContext(ns.t, ns.ctx, ns.options, name)
	data := make(map[string]string, len(sec.Data))
	for k, v := range sec.Data {
		data[k] = string(v)
	}
	return &KV{t: ns.t, ns: ns.name, kind: "Secret", name: name, data: data}
}

// ConfigMap selects a ConfigMap and reads its data, failing the test if the
// ConfigMap does not exist.
func (ns *Namespace) ConfigMap(name string) *KV {
	ns.t.Helper()
	cm := k8s.GetConfigMapContext(ns.t, ns.ctx, ns.options, name)
	data := make(map[string]string, len(cm.Data))
	for k, v := range cm.Data {
		data[k] = v
	}
	return &KV{t: ns.t, ns: ns.name, kind: "ConfigMap", name: name, data: data}
}

// KV is a selected key/value resource (Secret or ConfigMap).
type KV struct {
	t    *testing.T
	ns   string
	kind string
	name string
	data map[string]string
}

// Field selects a single data key within the resource.
func (kv *KV) Field(key string) *Field {
	val, ok := kv.data[key]
	return &Field{parent: kv, key: key, val: val, present: ok}
}

// FieldCount asserts the resource has exactly n data keys, then keeps chaining.
func (kv *KV) FieldCount(n int) *KV {
	assert.Lenf(kv.t, kv.data, n, "%s %s/%s: unexpected field count", kv.kind, kv.ns, kv.name)
	return kv
}

// Field is a selected (resource, field) pair; terminal assertions return the
// parent KV so calls chain fluently.
type Field struct {
	parent  *KV
	key     string
	val     string
	present bool
}

// Equals asserts the field value matches want.
func (f *Field) Equals(want string) *KV {
	require.Truef(f.parent.t, f.present, "%s %s/%s: field %q not present", f.parent.kind, f.parent.ns, f.parent.name, f.key)
	assert.Equalf(f.parent.t, want, f.val, "%s %s/%s: field %q", f.parent.kind, f.parent.ns, f.parent.name, f.key)
	return f.parent
}

// NotEmpty asserts the field is present and non-empty.
func (f *Field) NotEmpty() *KV {
	require.Truef(f.parent.t, f.present, "%s %s/%s: field %q not present", f.parent.kind, f.parent.ns, f.parent.name, f.key)
	assert.NotEmptyf(f.parent.t, f.val, "%s %s/%s: field %q is empty", f.parent.kind, f.parent.ns, f.parent.name, f.key)
	return f.parent
}

// Absent asserts the field is not present on the resource.
func (f *Field) Absent() *KV {
	assert.Falsef(f.parent.t, f.present, "%s %s/%s: field %q unexpectedly present", f.parent.kind, f.parent.ns, f.parent.name, f.key)
	return f.parent
}

// -----------------------------------------------------------------------------
// Waiting + listing + parity.
// -----------------------------------------------------------------------------

// WaitForCondition blocks until `kubectl wait --for=condition=<condition>`
// succeeds for the named resource, dumping a describe on failure.
func (ns *Namespace) WaitForCondition(kind, name, condition string, timeout time.Duration) {
	ns.t.Helper()
	_, err := k8s.RunKubectlAndGetOutputContextE(ns.t, ns.ctx, ns.options,
		"wait", "--for=condition="+condition, kind+"/"+name, "--timeout="+timeout.String())
	if err != nil {
		desc, _ := k8s.RunKubectlAndGetOutputContextE(ns.t, ns.ctx, ns.options, "describe", kind, name)
		ns.t.Fatalf("%s %s/%s did not reach condition %q in time:\n%s", kind, ns.name, name, condition, desc)
	}
}

// SecretNames lists the names of every Secret in the namespace.
func (ns *Namespace) SecretNames() []string {
	ns.t.Helper()
	out, err := k8s.RunKubectlAndGetOutputContextE(ns.t, ns.ctx, ns.options,
		"get", "secret", "-o", "jsonpath={range .items[*]}{.metadata.name}{\"\\n\"}{end}")
	require.NoError(ns.t, err)
	var names []string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			names = append(names, line)
		}
	}
	return names
}

// AssertSecretParity verifies every Secret in namespace a has a byte-identical
// counterpart (decoded data) in namespace b. This catches any key the explicit
// declarative field assertions don't enumerate.
func AssertSecretParity(t *testing.T, a, b *Namespace) {
	t.Helper()
	names := a.SecretNames()
	require.NotEmptyf(t, names, "no Secrets found in %s -- check chart toggles", a.name)

	for _, name := range names {
		as, err := k8s.GetSecretContextE(t, a.ctx, a.options, name)
		if err != nil {
			t.Errorf("[MISSING] secret %q could not be read in %s: %v", name, a.name, err)
			continue
		}
		bs, err := k8s.GetSecretContextE(t, b.ctx, b.options, name)
		if err != nil {
			t.Errorf("[MISSING] secret %q not found in %s", name, b.name)
			continue
		}
		if diff := cmp.Diff(decodeBytes(as.Data), decodeBytes(bs.Data)); diff != "" {
			t.Errorf("[MISMATCH] secret %q differs between %s and %s (-%s +%s):\n%s", name, a.name, b.name, a.name, b.name, diff)
		} else {
			t.Logf("[OK] %s (%d keys)", name, len(as.Data))
		}
	}
}

func decodeBytes(in map[string][]byte) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = string(v)
	}
	return out
}
