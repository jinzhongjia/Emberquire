package locales

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

func catalogKeys(t *testing.T, path string) map[string]bool {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	keys := map[string]bool{}
	for key := range raw {
		if strings.HasPrefix(key, "@") || key == "@@locale" {
			continue
		}
		keys[key] = true
	}
	return keys
}

func accessorName(key string) string {
	if key == "" {
		return ""
	}
	return strings.ToUpper(key[:1]) + key[1:]
}

func TestCatalogsAndGeneratedAccessorsMatch(t *testing.T) {
	en := catalogKeys(t, "en.json")
	zh := catalogKeys(t, "zh-Hans.json")
	for key := range en {
		if !zh[key] {
			t.Errorf("key %q present in en.json but missing from zh-Hans.json", key)
		}
	}
	for key := range zh {
		if !en[key] {
			t.Errorf("key %q present in zh-Hans.json but missing from en.json", key)
		}
	}
	if len(en) == 0 {
		t.Fatal("en.json has no keys")
	}

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "catalog_gen.go", nil, 0)
	if err != nil {
		t.Fatalf("parse catalog_gen.go: %v", err)
	}
	funcs := map[string]bool{}
	methods := map[string]bool{}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name == nil {
			continue
		}
		if fn.Recv == nil {
			funcs[fn.Name.Name] = true
			continue
		}
		if len(fn.Recv.List) == 1 {
			recv := fn.Recv.List[0].Type
			if star, ok := recv.(*ast.StarExpr); ok {
				recv = star.X
			}
			if ident, ok := recv.(*ast.Ident); ok && ident.Name == "Messages" {
				methods[fn.Name.Name] = true
			}
		}
	}
	expected := map[string]bool{}
	for key := range en {
		name := accessorName(key)
		expected[name] = true
		if !funcs[name] {
			t.Errorf("catalog_gen.go missing package accessor %s for key %q", name, key)
		}
		if !methods[name] {
			t.Errorf("catalog_gen.go missing Messages method %s for key %q", name, key)
		}
	}
	for name := range funcs {
		if name == "In" || name == "init" {
			continue
		}
		if !expected[name] {
			t.Errorf("catalog_gen.go has stale accessor %s with no catalog key", name)
		}
	}
	for name := range methods {
		if !expected[name] {
			t.Errorf("catalog_gen.go has stale Messages method %s with no catalog key", name)
		}
	}
}
