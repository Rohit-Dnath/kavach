package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// withUpdateEnv runs the update check as release current against a fake
// GitHub that serves the handler, with a private cache.
func withUpdateEnv(t *testing.T, current string, h http.HandlerFunc) *atomic.Int32 {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		h(w, r)
	}))
	t.Cleanup(srv.Close)

	oldVersion, oldAPI, oldHTML, oldPath := version, updateAPIURL, updateHTMLURL, updateCachePath
	t.Cleanup(func() { version, updateAPIURL, updateHTMLURL, updateCachePath = oldVersion, oldAPI, oldHTML, oldPath })
	version = current
	updateAPIURL = srv.URL + "/api"
	updateHTMLURL = srv.URL + "/html"
	cache := filepath.Join(t.TempDir(), "kavach", "update-check.json")
	updateCachePath = func() (string, error) { return cache, nil }
	for _, k := range []string{"CI", "KAVACH_NO_UPDATE_CHECK", "DO_NOT_TRACK"} {
		t.Setenv(k, "")
	}
	return &hits
}

func releaseAPI(tag string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api" {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{
			"tag_name": tag,
			"html_url": "https://github.com/kavachlabs/kavach/releases/tag/" + tag,
		})
	}
}

func TestNewerVersion(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"v0.7.1", "0.7.0", true},
		{"0.7.0", "v0.7.0", false},
		{"0.7.0", "0.7.1", false},
		{"1.0.0", "0.99.99", true},
		{"0.7.1", "0.7.1-rc1", true},
		{"0.7.1-rc1", "0.7.1", false},
		{"0.7.1-rc2", "0.7.1-rc1", true},
		{"0.10.0", "0.9.0", true},
		{"garbage", "0.1.0", false},
		{"0.2.0", "garbage", false},
	} {
		if got := newerVersion(c.a, c.b); got != c.want {
			t.Errorf("newerVersion(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestUpdateCheckFindsNewerRelease(t *testing.T) {
	hits := withUpdateEnv(t, "0.6.0", releaseAPI("v0.7.0"))
	info := refreshUpdateCache(context.Background())
	if info == nil || info.Latest != "v0.7.0" || info.Current != "0.6.0" || info.Upgrade == "" {
		t.Fatalf("refresh: %+v", info)
	}
	if n := updateNotice(); n == nil || n.Latest != "v0.7.0" {
		t.Fatalf("cached notice: %+v", n)
	}
	// A fresh cache means no second request.
	refreshUpdateCache(context.Background())
	if hits.Load() != 1 {
		t.Fatalf("got %d requests, want 1", hits.Load())
	}
}

func TestUpdateCheckStaleCacheRefreshes(t *testing.T) {
	hits := withUpdateEnv(t, "0.6.0", releaseAPI("v0.7.0"))
	writeUpdateCache(updateCache{CheckedAt: time.Now().Add(-25 * time.Hour), Latest: "v0.6.5"})
	if info := refreshUpdateCache(context.Background()); info == nil || info.Latest != "v0.7.0" {
		t.Fatalf("refresh: %+v", info)
	}
	if hits.Load() != 1 {
		t.Fatalf("got %d requests, want 1", hits.Load())
	}
}

func TestUpdateCheckUpToDate(t *testing.T) {
	withUpdateEnv(t, "0.7.0", releaseAPI("v0.7.0"))
	if info := refreshUpdateCache(context.Background()); info != nil {
		t.Fatalf("same version reported as update: %+v", info)
	}
}

func TestUpdateCheckSkips(t *testing.T) {
	for _, c := range []struct{ name, version, env string }{
		{"dev build", "0.1.0-dev", ""},
		{"empty version", "", ""},
		{"CI", "0.6.0", "CI"},
		{"opt out", "0.6.0", "KAVACH_NO_UPDATE_CHECK"},
		{"do not track", "0.6.0", "DO_NOT_TRACK"},
	} {
		t.Run(c.name, func(t *testing.T) {
			hits := withUpdateEnv(t, c.version, releaseAPI("v0.7.0"))
			if c.env != "" {
				t.Setenv(c.env, "1")
			}
			if info := refreshUpdateCache(context.Background()); info != nil {
				t.Fatalf("got notice %+v", info)
			}
			if updateNotice() != nil || hits.Load() != 0 {
				t.Fatalf("got %d requests, want 0", hits.Load())
			}
		})
	}
}

func TestUpdateCheckFailureIsCachedAndQuiet(t *testing.T) {
	hits := withUpdateEnv(t, "0.6.0", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	if info := refreshUpdateCache(context.Background()); info != nil {
		t.Fatalf("got notice %+v", info)
	}
	c, ok := readUpdateCache()
	if !ok || c.CheckedAt.IsZero() {
		t.Fatalf("failure not cached: %+v", c)
	}
	before := hits.Load()
	refreshUpdateCache(context.Background())
	if hits.Load() != before {
		t.Fatal("failed check retried within a day")
	}
}

func TestUpdateCheckFailureKeepsLastKnownRelease(t *testing.T) {
	withUpdateEnv(t, "0.6.0", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "rate limited", http.StatusForbidden)
	})
	writeUpdateCache(updateCache{CheckedAt: time.Now().Add(-48 * time.Hour), Latest: "v0.7.0"})
	if info := refreshUpdateCache(context.Background()); info == nil || info.Latest != "v0.7.0" {
		t.Fatalf("lost last known release: %+v", info)
	}
}

func TestUpdateCheckRedirectFallback(t *testing.T) {
	withUpdateEnv(t, "0.6.0", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/html" {
			w.Header().Set("Location", "https://github.com/kavachlabs/kavach/releases/tag/v0.8.0")
			w.WriteHeader(http.StatusFound)
			return
		}
		http.Error(w, "rate limited", http.StatusForbidden)
	})
	info := refreshUpdateCache(context.Background())
	if info == nil || info.Latest != "v0.8.0" || !strings.HasSuffix(info.URL, "/v0.8.0") {
		t.Fatalf("fallback: %+v", info)
	}
}

func TestUpdateCheckCanceledLeavesCache(t *testing.T) {
	withUpdateEnv(t, "0.6.0", func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	refreshUpdateCache(ctx)
	if _, ok := readUpdateCache(); ok {
		t.Fatal("a canceled check was cached")
	}
}

func TestMCPUpdateNoticeFromCache(t *testing.T) {
	hits := withUpdateEnv(t, "0.6.0", releaseAPI("v0.7.0"))
	writeUpdateCache(updateCache{CheckedAt: time.Now(), Latest: "v0.7.0", URL: "https://example.test/v0.7.0"})
	dir := filepath.ToSlash(t.TempDir())
	resps := mcpSession(t,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		call(2, "kavach_list_incidents", `{"dir":"`+dir+`"}`),
		call(3, "kavach_list_incidents", `{"dir":"`+dir+`"}`),
	)
	if len(resps) != 3 {
		t.Fatalf("got %d messages, want 3: %v", len(resps), resps)
	}
	init := resps[0]["result"].(map[string]any)
	if !strings.Contains(init["instructions"].(string), "kavach v0.7.0 is available (this is v0.6.0)") {
		t.Fatalf("instructions lack the notice: %v", init["instructions"])
	}
	if _, ok := init["capabilities"].(map[string]any)["logging"]; !ok {
		t.Fatalf("logging capability not declared: %v", init["capabilities"])
	}
	first := resps[1]["result"].(map[string]any)
	second := resps[2]["result"].(map[string]any)
	if n := len(first["content"].([]any)); n != 2 {
		t.Fatalf("first tool result has %d content blocks, want 2", n)
	}
	if !strings.Contains(first["content"].([]any)[1].(map[string]any)["text"].(string), "v0.7.0") {
		t.Fatalf("notice block: %v", first["content"])
	}
	if n := len(second["content"].([]any)); n != 1 {
		t.Fatalf("second tool result has %d content blocks, want 1", n)
	}
	a, _ := json.Marshal(first["structuredContent"])
	b, _ := json.Marshal(second["structuredContent"])
	if string(a) != string(b) {
		t.Fatalf("structuredContent changed: %s vs %s", a, b)
	}
	if hits.Load() != 0 {
		t.Fatalf("fresh cache still made %d requests", hits.Load())
	}
}

func TestMCPUpdateNoticeLateLogNotification(t *testing.T) {
	release := make(chan struct{})
	withUpdateEnv(t, "0.6.0", func(w http.ResponseWriter, r *http.Request) {
		<-release
		releaseAPI("v0.7.0")(w, r)
	})

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan error, 1)
	go func() { done <- serveMCP(inR, outW); outW.Close() }()
	dec := json.NewDecoder(bufio.NewReader(outR))
	next := func() map[string]any {
		t.Helper()
		var m map[string]any
		if err := dec.Decode(&m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	send := func(s string) {
		t.Helper()
		if _, err := io.WriteString(inW, s+"\n"); err != nil {
			t.Fatal(err)
		}
	}

	send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	init := next()
	if strings.Contains(init["result"].(map[string]any)["instructions"].(string), "Update available") {
		t.Fatal("notice before the check finished")
	}
	close(release)
	msg := next()
	params, _ := msg["params"].(map[string]any)
	if msg["method"] != "notifications/message" || params["level"] != "warning" ||
		!strings.Contains(params["data"].(string), "v0.7.0") {
		t.Fatalf("want a warning log notification, got %v", msg)
	}
	send(call(2, "kavach_list_incidents", `{"dir":"`+filepath.ToSlash(t.TempDir())+`"}`))
	if n := len(next()["result"].(map[string]any)["content"].([]any)); n != 2 {
		t.Fatalf("tool result after late notice has %d blocks, want 2", n)
	}
	send(call(3, "kavach_list_incidents", `{"dir":"`+filepath.ToSlash(t.TempDir())+`"}`))
	if n := len(next()["result"].(map[string]any)["content"].([]any)); n != 1 {
		t.Fatalf("second tool result has %d blocks, want 1", n)
	}
	inW.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
