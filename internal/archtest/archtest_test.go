// Package archtest holds the modularity fitness functions of
// docs/architecture.md §5. They read the real import graph with
// `go list -deps -json ./...` and the real source of every non-test file.
package archtest

import (
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type listedPackage struct {
	ImportPath string
	Dir        string
	GoFiles    []string
	CgoFiles   []string
	Imports    []string
	Deps       []string
	Module     *struct {
		Path string
		Main bool
	}
}

// loadModule lists the main module's packages. Test files are not part of
// Imports, Deps or GoFiles, which is what the rules need.
func loadModule(t *testing.T) (string, []listedPackage) {
	t.Helper()
	gomod, err := exec.CommandContext(t.Context(), "go", "env", "GOMOD").Output()
	if err != nil {
		t.Fatalf("go env GOMOD: %v", err)
	}
	cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", "-json", "./...")
	cmd.Dir = filepath.Dir(strings.TrimSpace(string(gomod)))
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	var module string
	var pkgs []listedPackage
	dec := json.NewDecoder(strings.NewReader(string(out)))
	for {
		var p listedPackage
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatalf("decode go list output: %v", err)
		}
		if p.Module != nil && p.Module.Main {
			module = p.Module.Path
			pkgs = append(pkgs, p)
		}
	}
	for _, want := range []string{"cmd/radar", "internal/platform", "internal/httpapi"} {
		if !slices.ContainsFunc(pkgs, func(p listedPackage) bool { return p.ImportPath == module+"/"+want }) {
			t.Fatalf("go list did not report %s/%s; the rules would pass vacuously", module, want)
		}
	}
	return module, pkgs
}

// netHTTPAllowed are the only internal packages that speak HTTP: the source
// client, the two model adapters and the two inbound servers.
var netHTTPAllowed = []string{"internal/socrata", "internal/embed", "internal/llm", "internal/httpapi", "internal/mcpserver"}

// modelSDKPrefixes are client libraries of model providers. Rule 3 also holds
// through outboundHTTP below for adapters written on net/http.
var modelSDKPrefixes = []string{
	"google.golang.org/genai",
	"github.com/google/generative-ai-go",
	"github.com/openai/",
	"github.com/sashabaranov/go-openai",
	"github.com/anthropics/",
	"github.com/cloudflare/cloudflare-go",
}

// pkgView is one package seen relative to the module root.
type pkgView struct {
	module string
	rel    string
	p      listedPackage
}

func (v pkgView) internal() bool         { return strings.HasPrefix(v.rel, "internal/") }
func (v pkgView) is(rels ...string) bool { return slices.Contains(rels, v.rel) }
func (v pkgView) has(list []string, rel string) bool {
	return slices.Contains(list, v.module+"/"+rel)
}

// importRules are the five rules of architecture.md §5 plus the net/http
// allowlist. cmd/ is the composition root: it wires socrata into ingest and
// mounts httpapi, so rules 1 and 2 apply to internal/ only.
var importRules = []func(pkgView) []string{
	ruleNoInboundDependency,
	ruleSocrataOnlyInIngest,
	ruleModelSDKOnlyInAdapters,
	ruleSQLQAWithoutCatalog,
	ruleNoCatchAllPackage,
	ruleNetHTTPAllowlist,
}

func ruleNoInboundDependency(v pkgView) []string {
	if !v.internal() || v.is("internal/httpapi", "internal/mcpserver") {
		return nil
	}
	var out []string
	for _, inbound := range []string{"internal/httpapi", "internal/mcpserver"} {
		if v.has(v.p.Deps, inbound) {
			out = append(out, fmt.Sprintf("rule 1: %s depends on %s", v.rel, inbound))
		}
	}
	return out
}

func ruleSocrataOnlyInIngest(v pkgView) []string {
	if v.internal() && !v.is("internal/ingest") && v.has(v.p.Imports, "internal/socrata") {
		return []string{fmt.Sprintf("rule 2: %s imports internal/socrata; only internal/ingest may", v.rel)}
	}
	return nil
}

func ruleModelSDKOnlyInAdapters(v pkgView) []string {
	if v.is("internal/embed", "internal/llm") {
		return nil
	}
	var out []string
	for _, imp := range v.p.Imports {
		if slices.ContainsFunc(modelSDKPrefixes, func(pre string) bool { return strings.HasPrefix(imp, pre) }) {
			out = append(out, fmt.Sprintf("rule 3: %s imports model SDK %s; only internal/embed and internal/llm may", v.rel, imp))
		}
	}
	return out
}

func ruleSQLQAWithoutCatalog(v pkgView) []string {
	if v.is("internal/sqlqa") && v.has(v.p.Deps, "internal/catalog") {
		return []string{"rule 4: internal/sqlqa depends on internal/catalog; it may only know the views"}
	}
	return nil
}

func ruleNoCatchAllPackage(v pkgView) []string {
	for _, elem := range strings.Split(v.rel, "/") {
		if slices.Contains([]string{"utils", "common", "helpers", "shared"}, elem) {
			return []string{fmt.Sprintf("rule 5: %s is a catch-all package", v.rel)}
		}
	}
	return nil
}

func ruleNetHTTPAllowlist(v pkgView) []string {
	if v.internal() && !v.is(netHTTPAllowed...) && slices.ContainsFunc(v.p.Imports, isNetHTTP) {
		return []string{fmt.Sprintf("net/http: %s imports net/http; only %v may", v.rel, netHTTPAllowed)}
	}
	return nil
}

func view(module string, p listedPackage) pkgView {
	return pkgView{module: module, rel: strings.TrimPrefix(strings.TrimPrefix(p.ImportPath, module), "/"), p: p}
}

func importViolations(module string, pkgs []listedPackage) []string {
	var out []string
	for _, p := range pkgs {
		for _, rule := range importRules {
			out = append(out, rule(view(module, p))...)
		}
	}
	return out
}

func isNetHTTP(imp string) bool { return imp == "net/http" || strings.HasPrefix(imp, "net/http/") }

// outboundHTTP are the net/http identifiers that build or send a request.
// Rule 3 cannot see where a request goes, so it keeps outbound calls in the
// packages whose destination is fixed: the source and the model adapters.
var outboundHTTP = []string{
	"net/http.Client", "net/http.Transport", "net/http.DefaultClient", "net/http.DefaultTransport",
	"net/http.NewRequest", "net/http.NewRequestWithContext",
	"net/http.Get", "net/http.Head", "net/http.Post", "net/http.PostForm",
}

var outboundAllowed = []string{"internal/socrata", "internal/embed", "internal/llm"}

// sourceViolations finds time.Now outside internal/platform and outbound HTTP
// outside outboundAllowed in non-test files.
func sourceViolations(module string, pkgs []listedPackage) ([]string, error) {
	var v []string
	for _, p := range pkgs {
		rel := view(module, p).rel
		for _, name := range slices.Concat(p.GoFiles, p.CgoFiles) {
			fv, err := fileViolations(filepath.Join(p.Dir, name), rel)
			if err != nil {
				return nil, err
			}
			v = append(v, fv...)
		}
	}
	return v, nil
}

// fileViolations applies the rules of sourceViolations to one file of the
// package at rel.
func fileViolations(file, rel string) ([]string, error) {
	uses, err := qualifiedUses(file, nil)
	if err != nil {
		return nil, err
	}
	var v []string
	for _, use := range uses {
		if use == "time.Now" && rel != "internal/platform" {
			v = append(v, fmt.Sprintf("%s uses time.Now; use platform.Clock (T-005)", file))
		}
		if slices.Contains(outboundHTTP, use) && !slices.Contains(outboundAllowed, rel) {
			v = append(v, fmt.Sprintf("rule 3: %s uses %s; outbound HTTP belongs to %v", file, use, outboundAllowed))
		}
	}
	return v, nil
}

// qualifiedUses returns "importpath.Name" for every package-qualified
// identifier in a file, resolving import aliases. src is read from filename
// when nil.
func qualifiedUses(filename string, src any) ([]string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), filename, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", filename, err)
	}
	imported := map[string]string{}
	for _, imp := range f.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			return nil, fmt.Errorf("import path in %s: %w", filename, err)
		}
		local := path.Base(p)
		if imp.Name != nil {
			local = imp.Name.Name
		}
		imported[local] = p
	}
	var uses []string
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if id, ok := sel.X.(*ast.Ident); ok && imported[id.Name] != "" {
			uses = append(uses, imported[id.Name]+"."+sel.Sel.Name)
		}
		return true
	})
	return uses, nil
}

func TestImportRules(t *testing.T) {
	module, pkgs := loadModule(t)
	for _, v := range importViolations(module, pkgs) {
		t.Error(v)
	}
}

func TestSourceRules(t *testing.T) {
	module, pkgs := loadModule(t)
	v, err := sourceViolations(module, pkgs)
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range v {
		t.Error(msg)
	}
}

// TestImportViolationsCatchEachRule proves the checker is not vacuous: every
// rule fires on a package graph built to break it.
func TestImportViolationsCatchEachRule(t *testing.T) {
	const m = "example.com/radar"
	pkg := func(rel string, imports, deps []string) listedPackage {
		return listedPackage{ImportPath: m + "/" + rel, Imports: imports, Deps: deps}
	}
	cases := []struct {
		name string
		pkg  listedPackage
		want string
	}{
		{"domain depends on httpapi", pkg("internal/search", nil, []string{m + "/internal/httpapi"}), "rule 1"},
		{"domain depends on mcpserver", pkg("internal/agent", nil, []string{m + "/internal/mcpserver"}), "rule 1"},
		{"catalog imports socrata", pkg("internal/catalog", []string{m + "/internal/socrata"}, nil), "rule 2"},
		{"search imports model SDK", pkg("internal/search", []string{"google.golang.org/genai"}, nil), "rule 3"},
		{"sqlqa depends on catalog", pkg("internal/sqlqa", nil, []string{m + "/internal/catalog"}), "rule 4"},
		{"utils package", pkg("internal/utils", nil, nil), "rule 5"},
		{"nested shared package", pkg("internal/search/shared", nil, nil), "rule 5"},
		{"graph imports net/http", pkg("internal/graph", []string{"net/http"}, nil), "net/http"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := importViolations(m, []listedPackage{tc.pkg})
			if len(v) != 1 || !strings.HasPrefix(v[0], tc.want) {
				t.Fatalf("violations = %q, want one starting with %q", v, tc.want)
			}
		})
	}
	allowed := []listedPackage{
		pkg("cmd/radar", []string{m + "/internal/socrata", m + "/internal/httpapi", "net/http"}, []string{m + "/internal/httpapi"}),
		pkg("internal/ingest", []string{m + "/internal/socrata"}, nil),
		pkg("internal/llm", []string{"net/http", "google.golang.org/genai"}, nil),
		pkg("internal/httpapi", []string{"net/http"}, []string{m + "/internal/mcpserver"}),
	}
	if v := importViolations(m, allowed); len(v) != 0 {
		t.Fatalf("allowed graph reported %q", v)
	}
}

func TestSourceViolationsCatchTimeNowAndOutboundHTTP(t *testing.T) {
	const m = "example.com/radar"
	dir := t.TempDir()
	src := "package x\n\nimport (\n\t\"net/http\"\n\t\"time\"\n)\n\n" +
		"func f() (*http.Request, error) {\n\t_ = time.Now()\n\treturn http.NewRequest(\"GET\", \"x\", nil)\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	at := func(rel string) []listedPackage {
		return []listedPackage{{ImportPath: m + "/" + rel, Dir: dir, GoFiles: []string{"x.go"}}}
	}
	cases := []struct {
		rel  string
		want []string
	}{
		{"internal/search", []string{"time.Now", "net/http.NewRequest"}},
		{"internal/platform", []string{"net/http.NewRequest"}},
		{"internal/socrata", []string{"time.Now"}},
	}
	for _, tc := range cases {
		t.Run(tc.rel, func(t *testing.T) {
			v, err := sourceViolations(m, at(tc.rel))
			if err != nil {
				t.Fatal(err)
			}
			if len(v) != len(tc.want) {
				t.Fatalf("violations = %q, want %d", v, len(tc.want))
			}
			for i, want := range tc.want {
				if !strings.Contains(v[i], want) {
					t.Errorf("violation %q does not mention %s", v[i], want)
				}
			}
		})
	}
}

func TestQualifiedUsesResolvesAliases(t *testing.T) {
	src := `package x
import (
	clock "time"
	h "net/http"
)
var now = clock.Now
func f() { _, _ = h.Get("x"); _ = clock.Second }
`
	uses, err := qualifiedUses("x.go", src)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"time.Now", "net/http.Get", "time.Second"} {
		if !slices.Contains(uses, want) {
			t.Errorf("uses = %q, missing %q", uses, want)
		}
	}
}
