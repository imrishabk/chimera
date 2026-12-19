package routes

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"go.yaml.in/yaml/v3"

	"github.com/imrishabk/chimera/server/worker/internal/handler"
	"github.com/imrishabk/chimera/server/worker/internal/service"
)

// openAPIOperations returns "METHOD /path" for every operation in
// docs/openapi.yaml, plus each operation's x-status.
func openAPIOperations(t *testing.T) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "docs", "openapi.yaml"))
	if err != nil {
		t.Fatalf("read openapi: %v", err)
	}
	var doc struct {
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse openapi: %v", err)
	}
	methods := map[string]bool{"get": true, "post": true, "put": true, "patch": true, "delete": true}
	ops := map[string]string{}
	for path, item := range doc.Paths {
		for method, node := range item {
			if !methods[method] {
				continue
			}
			var op struct {
				Status  string           `yaml:"x-status"`
				Servers []map[string]any `yaml:"servers"`
			}
			if err := node.Decode(&op); err != nil {
				t.Fatalf("decode %s %s: %v", method, path, err)
			}
			if len(op.Servers) > 0 {
				continue // served outside the /api router (e.g. /metrics)
			}
			ops[strings.ToUpper(method)+" "+path] = op.Status
		}
	}
	return ops
}

// registeredRoutes walks a router built with every optional handler present.
func registeredRoutes(t *testing.T) map[string]bool {
	t.Helper()
	svc := &service.Services{Auth: routeAuthService{}, Chat: routeChatService{}}
	h := handler.NewHandlers(svc)
	h.Ingest = handler.NewIngestJobHandler(nil, nil, routeChatService{})
	h.Query = handler.NewQueryHandler(nil, routeChatService{})
	h.Ready = handler.NewReadyHandler(false)
	h.Agent = handler.NewAgentHandler(nil)
	r := Configure(svc, h)

	routes := map[string]bool{}
	err := chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		route = strings.TrimSuffix(route, "/")
		if route == "" {
			route = "/"
		}
		route = strings.ReplaceAll(route, "/*", "")
		routes[method+" "+route] = true
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	return routes
}

func TestRoutesMatchOpenAPI(t *testing.T) {
	ops := openAPIOperations(t)
	routes := registeredRoutes(t)

	var undocumented, missing, stale []string
	for route := range routes {
		if _, ok := ops[route]; !ok {
			undocumented = append(undocumented, route)
		}
	}
	for op, status := range ops {
		served := routes[op]
		switch {
		case !served && status != "planned":
			missing = append(missing, op+" (x-status: "+status+")")
		case served && status == "planned":
			stale = append(stale, op)
		}
	}
	sort.Strings(undocumented)
	sort.Strings(missing)
	sort.Strings(stale)
	if len(undocumented) > 0 {
		t.Errorf("routes missing from docs/openapi.yaml:\n  %s", strings.Join(undocumented, "\n  "))
	}
	if len(missing) > 0 {
		t.Errorf("documented operations the router does not serve:\n  %s", strings.Join(missing, "\n  "))
	}
	if len(stale) > 0 {
		t.Errorf("operations marked x-status: planned that are implemented:\n  %s", strings.Join(stale, "\n  "))
	}
}
