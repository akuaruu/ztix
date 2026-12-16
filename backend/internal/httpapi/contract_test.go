package httpapi

import (
	"bufio"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// TestOpenAPIMatchesRoutes memastikan setiap route yang didaftarkan di api.go
// tercatat di docs/api/openapi.yaml, dan sebaliknya. Test ini sengaja hanya
// membandingkan method + path, karena bentuk body dijaga lewat review.
func TestOpenAPIMatchesRoutes(t *testing.T) {
	src, err := os.ReadFile("api.go")
	if err != nil {
		t.Fatal(err)
	}
	code := map[string]bool{}
	for _, m := range regexp.MustCompile(`mux\.HandleFunc\("([A-Z]+) ([^"]+)"`).FindAllStringSubmatch(string(src), -1) {
		code[m[1]+" "+m[2]] = true
	}

	f, err := os.Open("../../../docs/api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	spec := map[string]bool{}
	pathRe := regexp.MustCompile(`^  (/[^:]+):\s*$`)
	methodRe := regexp.MustCompile(`^    (get|post|put|patch|delete):\s*$`)
	current, inPaths := "", false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "paths:":
			inPaths = true
		case inPaths && line != "" && !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "#"):
			inPaths = false
		case inPaths && pathRe.MatchString(line):
			current = pathRe.FindStringSubmatch(line)[1]
		case inPaths && methodRe.MatchString(line):
			spec[strings.ToUpper(methodRe.FindStringSubmatch(line)[1])+" "+current] = true
		}
	}
	if len(spec) == 0 {
		t.Fatal("tidak ada operasi terbaca dari openapi.yaml")
	}

	var missingInSpec, missingInCode []string
	for r := range code {
		if !spec[r] {
			missingInSpec = append(missingInSpec, r)
		}
	}
	for r := range spec {
		if !code[r] {
			missingInCode = append(missingInCode, r)
		}
	}
	sort.Strings(missingInSpec)
	sort.Strings(missingInCode)
	if len(missingInSpec) > 0 {
		t.Errorf("route ada di kode tetapi belum ada di openapi.yaml:\n  %s", strings.Join(missingInSpec, "\n  "))
	}
	if len(missingInCode) > 0 {
		t.Errorf("operasi ada di openapi.yaml tetapi tidak ada di kode:\n  %s", strings.Join(missingInCode, "\n  "))
	}
	t.Logf("%d route cocok", len(code))
}
