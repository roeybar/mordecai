// Command gocheck checks the module without third-party dependencies.
package main

import (
	"bufio"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const modulePath = "github.com/roeybar/mordecai/mcp-go/"

type layer struct {
	class string
	stage string
}

type source struct {
	name string
	file *ast.File
	data []byte
	deps map[string]string
}

func allImports(src source) []string {
	result := []string{}
	for _, imp := range src.file.Imports {
		value, err := strconv.Unquote(imp.Path.Value)
		if err == nil {
			result = append(result, value)
		}
	}
	return result
}

// GoFiles lists source files, including tests and the tools-tagged dependency file.
// It excludes .git metadata, testdata fixtures, .check (test wrapper caches and
// run artifacts), and .lane-temp (local test runner scratch space and logs).
func GoFiles(root string) ([]string, error) {
	files := []string{}
	err := walk(root, func(name string, entry fs.DirEntry) error {
		if strings.HasSuffix(name, ".go") {
			files = append(files, name)
		}
		return nil
	}, false)
	sort.Strings(files)
	return files, err
}

func walk(root string, visit func(string, fs.DirEntry) error, fixtures bool) error {
	return filepath.WalkDir(root, func(full string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, full)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", ".check", ".lane-temp":
				return filepath.SkipDir
			case "testdata":
				if !fixtures {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink is not a source file: %s", name)
		}
		return visit(name, entry)
	})
}

func readLayers(root string) (map[string]layer, map[string][]string, error) {
	data, err := os.ReadFile(filepath.Join(root, "devtools", "layers.txt"))
	if err != nil {
		return nil, nil, err
	}
	layers := map[string]layer{}
	seams := map[string][]string{}
	for n, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		if len(fields) < 3 {
			return nil, nil, fmt.Errorf("layers.txt:%d: expected class path stage", n+1)
		}
		if fields[0] == "seam" {
			seams[fields[1]] = append(seams[fields[1]], fields[2])
			continue
		}
		switch fields[0] {
		case "core", "pureshell", "shell", "kit", "devtool":
		default:
			return nil, nil, fmt.Errorf("layers.txt:%d: unknown class", n+1)
		}
		if _, exists := layers[fields[1]]; exists {
			return nil, nil, fmt.Errorf("layers.txt:%d: duplicate package", n+1)
		}
		layers[fields[1]] = layer{class: fields[0], stage: fields[2]}
	}
	return layers, seams, nil
}

func landedSet(value string) map[string]bool {
	if value == "" {
		return nil
	}
	set := map[string]bool{}
	for _, field := range strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == ';'
	}) {
		set[field] = true
	}
	return set
}

func sources(root string) ([]source, error) {
	names, err := GoFiles(root)
	if err != nil {
		return nil, err
	}
	result := []source{}
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil {
			return nil, err
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, name, data, parser.ParseComments)
		if err != nil {
			return nil, err
		}
		deps := map[string]string{}
		for _, imp := range file.Imports {
			value, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return nil, err
			}
			alias := path.Base(value)
			if imp.Name != nil {
				alias = imp.Name.Name
			}
			deps[alias] = value
		}
		result = append(result, source{name: name, file: file, data: data, deps: deps})
	}
	return result, nil
}

// Check runs one rule. Findings are sorted and errors indicate unusable input.
// An empty landed value selects strict checking of all stages.
func Check(rule, root, landed string) ([]string, error) {
	findings := []string{}
	add := func(name, message string) {
		findings = append(findings, name+": "+rule+": "+message)
	}
	switch rule {
	case "ascii", "casesize":
		err := walk(root, func(name string, entry fs.DirEntry) error {
			fixture := strings.Contains("/"+name, "/testdata/")
			if rule == "casesize" {
				info, err := entry.Info()
				if err != nil {
					return err
				}
				if fixture && !strings.HasPrefix(name, "vectors/testdata/reference/") && info.Size() > 65536 {
					add(name, "fixture exceeds 65536 bytes")
				}
				if info.Size() > 1048576 {
					add(name, "file exceeds 1048576 bytes")
				}
				return nil
			}
			if strings.HasPrefix(name, "internal/rules/text/") || strings.HasPrefix(name, "internal/scan/floor/") ||
				fixture && !strings.HasSuffix(name, ".json") {
				return nil
			}
			data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
			if err != nil {
				return err
			}
			for _, b := range data {
				if b > 127 {
					add(name, "non-ASCII byte")
					break
				}
			}
			return nil
		}, true)
		sort.Strings(findings)
		return findings, err
	case "pins":
		data, err := os.ReadFile(filepath.Join(root, "devtools", "pins"))
		if err != nil {
			return nil, err
		}
		_, err = ParsePins(string(data))
		if err != nil {
			add("devtools/pins", err.Error())
			return findings, nil
		}
		mod, err := os.ReadFile(filepath.Join(root, "go.mod"))
		if err != nil {
			if !os.IsNotExist(err) {
				return nil, err
			}
			add("go.mod", "missing")
		} else {
			if direct := directRequires(string(mod)); len(direct) != 2 ||
				direct[0] != "github.com/modelcontextprotocol/go-sdk" || direct[1] != "golang.org/x/text" {
				add("go.mod", "direct requirements must be exactly the MCP SDK and x/text")
			}
		}
		for _, name := range []string{"go.mod", "go.sum"} {
			data, err := os.ReadFile(filepath.Join(root, name))
			if err != nil {
				if !os.IsNotExist(err) {
					return nil, err
				}
				continue
			}
			for _, line := range strings.Split(string(data), "\n") {
				if strings.HasPrefix(line, "modernc.org/") {
					add(name, "SQLite module listed")
					break
				}
			}
		}
		err = walk(root, func(name string, entry fs.DirEntry) error {
			if path.Base(name) == "Dockerfile" {
				add(name, "no Dockerfile ships")
			}
			return nil
		}, true)
		sort.Strings(findings)
		return findings, err
	case "layers", "pureshell", "noglobals", "testrules", "testimports", "presence", "buildtags":
	default:
		return nil, fmt.Errorf("unknown rule %q", rule)
	}
	layers, seams, err := readLayers(root)
	if err != nil {
		return nil, err
	}
	files, err := sources(root)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	productionDeps := map[string]map[string]bool{}
	for _, src := range files {
		pkg := path.Dir(src.name)
		seen[pkg] = true
		if !strings.HasSuffix(src.name, "_test.go") {
			if productionDeps[pkg] == nil {
				productionDeps[pkg] = map[string]bool{}
			}
			for _, dep := range allImports(src) {
				productionDeps[pkg][strings.TrimPrefix(dep, modulePath)] = true
			}
		}
	}
	serial := map[string]bool{}
	if data, err := os.ReadFile(filepath.Join(root, "devtools", "serial.txt")); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
				serial[line] = true
			}
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	for _, src := range files {
		pkg := path.Dir(src.name)
		class := layers[pkg].class
		isTest := strings.HasSuffix(src.name, "_test.go")
		switch rule {
		case "layers", "pureshell":
			for _, dep := range allImports(src) {
				target := strings.TrimPrefix(dep, modulePath)
				if layers[target].class == "kit" && !isTest {
					add(src.name, "kit imported outside tests: "+dep)
				}
				if isTest || class != "core" && class != "pureshell" {
					continue
				}
				banned := false
				switch dep {
				case "os", "net", "net/http", "os/exec", "database/sql", "io/fs", "crypto/rand":
					banned = true
				}
				if c := layers[target].class; c == "shell" || c == "kit" || c == "devtool" {
					banned = true
				}
				if src.deps["."] == dep && (dep == "time" || dep == "math/rand" || dep == "math/rand/v2") {
					banned = true
				}
				if banned {
					add(src.name, "forbidden import: "+dep)
				}
			}
			if !isTest && (class == "core" || class == "pureshell") {
				ast.Inspect(src.file, func(node ast.Node) bool {
					dep, name := selector(src, node)
					if dep == "time" && (name == "Now" || name == "Sleep") ||
						dep == "os" && name == "Getenv" || randomEffect(dep, name) {
						add(src.name, "forbidden effect: "+dep+"."+name)
					}
					return true
				})
			}
		case "noglobals":
			checkGlobals(src, class, add)
		case "testrules":
			if isTest {
				checkTests(src, serial, add)
			}
		case "testimports":
			if !isTest {
				continue
			}
			allowed := map[string]bool{pkg: true}
			for dep := range productionDeps[pkg] {
				allowed[dep] = true
				allowed[dep+"/storetest"] = true
				for kit, info := range layers {
					if info.class == "kit" && strings.HasPrefix(kit, dep+"/") {
						allowed[kit] = true
					}
				}
			}
			for _, target := range seams[pkg] {
				allowed[target] = true
				for kit, info := range layers {
					if info.class == "kit" && strings.HasPrefix(kit, target+"/") {
						allowed[kit] = true
					}
				}
			}
			for _, dep := range allImports(src) {
				if strings.HasPrefix(dep, modulePath) && !allowed[strings.TrimPrefix(dep, modulePath)] {
					add(src.name, "test import is not a dependency or seam: "+dep)
				}
			}
		case "buildtags":
			allowedTag := ""
			switch src.name {
			case "internal/store/alive_windows.go":
				allowedTag = "//go:build windows"
			case "internal/store/alive_unix.go":
				allowedTag = "//go:build !windows"
			}
			for _, line := range strings.Split(string(src.data), "\n") {
				if strings.HasPrefix(strings.TrimSpace(line), "//go:build") &&
					!(pkg == "devtools/deps" && strings.TrimSpace(line) == "//go:build tools") &&
					strings.TrimSpace(line) != allowedTag {
					add(src.name, "unapproved build tag")
				}
				if strings.HasPrefix(strings.TrimSpace(line), "// +build") {
					add(src.name, "legacy build tag")
				}
			}
			base := strings.TrimSuffix(strings.TrimSuffix(path.Base(src.name), ".go"), "_test")
			parts := strings.Split(base, "_")
			if len(parts) > 1 && allowedTag == "" {
				word := parts[len(parts)-1]
				if strings.Contains(" aix android darwin dragonfly freebsd hurd illumos ios js linux nacl netbsd openbsd plan9 solaris wasip1 windows zos 386 amd64 amd64p32 arm arm64 loong64 mips mipsle mips64 mips64le ppc64 ppc64le riscv64 s390x sparc64 wasm ", " "+word+" ") {
					add(src.name, "platform file suffix")
				}
			}
		}
	}
	if rule == "presence" {
		stages := landedSet(landed)
		for pkg, info := range layers {
			if (stages == nil || stages[info.stage]) && !seen[pkg] {
				add(pkg, "missing landed package "+info.stage)
			}
			if stages != nil && !stages[info.stage] && seen[pkg] {
				add(pkg, "package exists before "+info.stage)
			}
		}
		for pkg := range seen {
			if _, ok := layers[pkg]; !ok {
				add(pkg, "unlisted package")
			}
		}
	}
	sort.Strings(findings)
	return findings, nil
}

func selector(src source, node ast.Node) (string, string) {
	sel, ok := node.(*ast.SelectorExpr)
	if !ok {
		return "", ""
	}
	ident, ok := sel.X.(*ast.Ident)
	if !ok || ident.Obj != nil {
		return "", ""
	}
	return src.deps[ident.Name], sel.Sel.Name
}

func randomEffect(dep, name string) bool {
	switch name {
	case "Rand", "Source", "Source64", "Zipf", "PCG", "ChaCha8":
		return false
	}
	return (dep == "math/rand" || dep == "math/rand/v2") && name != "" && !strings.HasPrefix(name, "New")
}

func checkGlobals(src source, class string, add func(string, string)) {
	for _, decl := range src.file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.Name == "init" {
			add(src.name, "init is forbidden")
		}
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.VAR {
			continue
		}
		for _, spec := range gen.Specs {
			value := spec.(*ast.ValueSpec)
			for i, name := range value.Names {
				allowed := false
				if class != "core" && name.Name != "_" {
					for _, comments := range []*ast.CommentGroup{gen.Doc, value.Doc} {
						if comments != nil {
							for _, comment := range comments.List {
								if strings.HasPrefix(comment.Text, "//go:embed ") {
									allowed = true
								}
							}
						}
					}
					if i < len(value.Values) {
						if call, ok := value.Values[i].(*ast.CallExpr); ok {
							dep, fn := selector(src, call.Fun)
							if dep == "regexp" && fn == "MustCompile" || dep == "errors" && fn == "New" && regexp.MustCompile(`^[Ee]rr[A-Z]`).MatchString(name.Name) {
								allowed = true
							}
						}
					}
				}
				if !allowed {
					add(src.name, "forbidden package variable: "+name.Name)
				}
			}
		}
	}
}

func parallel(body *ast.BlockStmt, receiver string) bool {
	if body == nil {
		return false
	}
	for _, statement := range body.List {
		expr, ok := statement.(*ast.ExprStmt)
		if !ok {
			continue
		}
		call, ok := expr.X.(*ast.CallExpr)
		if !ok {
			continue
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			continue
		}
		ident, ok := sel.X.(*ast.Ident)
		if ok && ident.Name == receiver && sel.Sel.Name == "Parallel" {
			return true
		}
	}
	return false
}

func testReceiver(params *ast.FieldList) string {
	if params == nil || len(params.List) == 0 || len(params.List[0].Names) == 0 {
		return ""
	}
	return params.List[0].Names[0].Name
}

func checkTests(src source, serial map[string]bool, add func(string, string)) {
	for _, decl := range src.file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil || fn.Name.Name == "TestMain" {
			continue
		}
		isFuzz := strings.HasPrefix(fn.Name.Name, "Fuzz")
		if serial[src.name+":"+fn.Name.Name] {
			continue
		}
		if strings.HasPrefix(fn.Name.Name, "Test") && !parallel(fn.Body, testReceiver(fn.Type.Params)) {
			add(src.name, fn.Name.Name+" lacks t.Parallel()")
		}
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			dep, name := selector(src, node)
			if dep == "os" && (name == "Setenv" || name == "Unsetenv" || name == "Chdir") ||
				dep == "flag" && name == "Set" || randomEffect(dep, name) {
				add(src.name, "forbidden test effect: "+dep+"."+name)
			}
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if ident, ok := sel.X.(*ast.Ident); ok && ident.Obj != nil {
				if sel.Sel.Name == "Setenv" || sel.Sel.Name == "Chdir" {
					add(src.name, "forbidden test method: "+sel.Sel.Name)
				}
				if !isFuzz && sel.Sel.Name == "Run" && len(call.Args) == 2 {
					if literal, ok := call.Args[1].(*ast.FuncLit); ok && !parallel(literal.Body, testReceiver(literal.Type.Params)) {
						add(src.name, "subtest lacks t.Parallel()")
					}
				}
			}
			return true
		})
	}
}

// ParsePins parses literal NAME=value lines without evaluating shell syntax.
func ParsePins(data string) (map[string]string, error) {
	pins := map[string]string{}
	scanner := bufio.NewScanner(strings.NewReader(data))
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		if !ok || !regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`).MatchString(name) || value == "" || strings.ContainsAny(value, "\r\x00") {
			return nil, fmt.Errorf("invalid literal pin: %q", line)
		}
		if _, exists := pins[name]; exists {
			return nil, fmt.Errorf("duplicate pin: %s", name)
		}
		switch name {
		case "GO_VERSION", "GO_IMAGE", "GOTOOLCHAIN", "UNICODE_VERSION", "LINT":
		default:
			return nil, fmt.Errorf("unknown pin: %s", name)
		}
		pins[name] = value
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	for _, name := range []string{"GO_VERSION", "GO_IMAGE", "GOTOOLCHAIN", "UNICODE_VERSION", "LINT"} {
		if pins[name] == "" {
			return nil, fmt.Errorf("missing pin: %s", name)
		}
	}
	if pins["GO_VERSION"] != "1.26.10" || pins["GOTOOLCHAIN"] != "local" || pins["UNICODE_VERSION"] != "15.0.0" || pins["GO_IMAGE"] != "golang:1.26.10-bookworm@sha256:23ce71337b726608afb1bc00986e630a05034a87a87ea1fc2cd1ae5cf33387eb" || pins["LINT"] != "in-module devtools/gocheck (stdlib only)" {
		return nil, fmt.Errorf("fixed pin differs from plan")
	}
	return pins, nil
}

func directRequires(gomod string) []string {
	direct := []string{}
	block := false
	for _, line := range strings.Split(gomod, "\n") {
		if strings.Contains(line, "// indirect") {
			continue
		}
		line, _, _ = strings.Cut(line, "//")
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if fields[0] == "require" {
			fields = fields[1:]
			if len(fields) == 1 && fields[0] == "(" {
				block = true
			} else if len(fields) >= 2 {
				direct = append(direct, fields[0])
			}
			continue
		}
		if fields[0] == ")" {
			block = false
			continue
		}
		if block && len(fields) >= 2 {
			direct = append(direct, fields[0])
		}
	}
	sort.Strings(direct)
	return direct
}
