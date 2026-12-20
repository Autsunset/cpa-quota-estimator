package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCoverageBrowser(t *testing.T) {
	if os.Getenv("CPA_BROWSER_TESTS") != "1" {
		t.Skip("set CPA_BROWSER_TESTS=1 to run the browser integration test")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal("browser integration requires Node.js 22 or newer")
	}
	var chrome string
	for _, name := range []string{"google-chrome", "chromium", "chromium-browser"} {
		if path, err := exec.LookPath(name); err == nil {
			chrome = path
			break
		}
	}
	if chrome == "" {
		t.Fatal("browser integration requires Chrome or Chromium")
	}
	artifacts := os.Getenv("CPA_BROWSER_ARTIFACT_DIR")
	if artifacts == "" {
		artifacts = t.TempDir()
	}
	artifacts, err = filepath.Abs(artifacts)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(artifacts, 0o755); err != nil {
		t.Fatal(err)
	}
	s, err := openStore(filepath.Join(t.TempDir(), "browser.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	if err = seedPrices(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	if err = s.upsertPrices(context.Background(), []price{{Model: "gpt-5.4", Input: 2.5, Output: 15, CacheRead: .25}}); err != nil {
		t.Fatal(err)
	}
	seedCoverageUsage(t, s, "a-mixed", true, true)
	seedCoverageUsage(t, s, "b-cpa", true, true)
	if _, err = s.db.ExecContext(context.Background(), `UPDATE usage_events
		SET input_tokens = 90000, output_tokens = 10000, cache_read_tokens = 72000
  WHERE total_tokens = 100000`); err != nil {
		t.Fatal(err)
	}
	if err = s.addDroppedUsageCount(context.Background(), 2); err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: defaultConfig(), store: s}
	defer a.shutdown()
	a.cfg.AnchorModel = legacyWeightReferenceModel
	catalog, err := loadPriceCatalog(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	a.cfg.PriceCatalog = catalog
	a.cfg.LearnedFit = &weightFit{EligibilityVersion: weightEligibilityVersion, Available: true, Models: []learnedModelWeights{
		{Model: "gpt-6.1-sol", Input: weightEstimate{Value: .5, PriorLocked: true},
			Cache: weightEstimate{Value: .04, Low: .035, High: .045, Identified: true}, Output: weightEstimate{Value: 2.5, PriorLocked: true}},
	}}
	a.cfg.LearnedFit.Fast = weightEstimate{Value: 2.5, Low: 2.2175, High: 2.7825, Identified: true}
	var failWrite, delayRead, failRefresh atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/test/fail-write" {
			failWrite.Store(true)
			return
		}
		if r.URL.Path == "/test/delay-read" {
			delayRead.Store(true)
			return
		}
		if r.URL.Path == "/test/fail-refresh" {
			failRefresh.Store(true)
			return
		}
		if r.URL.Path == "/catalog" {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"providers":{"openai":{"models":{"gpt-6-sol":{"cost":{"input":2,"output":10,"cache_read":0.2,"cache_write":2.5}}}}}}`)
			return
		}
		if r.URL.Path == "/credits" {
			io.WriteString(w, "## Token rates\n| GPT-6 Sol | 50 | 5 | 250 |\n")
			return
		}
		if r.URL.Path == "/v0/management/auth-files" {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"files":[{"name":"a-mixed","provider":"codex","plan_type":"pro"},{"name":"b-cpa","provider":"codex","plan_type":"pro"},{"name":"waiting-cpa","provider":"codex","plan_type":"plus"}]}`)
			return
		}
		if r.URL.Path == "/mobile-host" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, `<meta name="viewport" content="width=device-width,initial-scale=1"><style>body{margin:0}iframe{border:0;width:100%;height:100dvh}</style><iframe src="/dashboard"></iframe>`)
			return
		}
		if r.URL.Path == "/" || r.URL.Path == "/dashboard" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(dashboardHTML)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/coverage-settings") && r.Method == "POST" && failWrite.Swap(false) {
			http.Error(w, "injected save failure", 500)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/summary") && failRefresh.Swap(false) {
			http.Error(w, "injected refresh failure", 500)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/summary") && r.URL.Query().Get("account") == "a-mixed" && delayRead.Swap(false) {
			time.Sleep(400 * time.Millisecond)
		}
		body, _ := io.ReadAll(r.Body)
		response := a.handleManagement(managementRequest{Method: r.Method, Path: strings.TrimPrefix(r.URL.Path, "/v0/management"), Query: r.URL.Query(), Body: body})
		for name, values := range response.Headers {
			for _, value := range values {
				w.Header().Add(name, value)
			}
		}
		w.WriteHeader(response.StatusCode)
		w.Write(response.Body)
	}))
	defer server.Close()
	a.cfg.PriceSourceURL = server.URL + "/catalog"
	a.cfg.CodexPriceSourceURL = server.URL + "/credits"
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, "web/coverage.browser-test.mjs", server.URL, chrome, artifacts)
	output, err := command.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatal(err)
	}
}
