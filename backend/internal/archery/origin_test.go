package archery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// TestSessionLoginOriginOmitsBasePath 模拟 Archery（Django）对 POST 请求 Origin 的
// 完整字符串校验：Origin 只能是 scheme://host[:port]，带上下文路径会被判 CSRF 失败。
func TestSessionLoginOriginOmitsBasePath(t *testing.T) {
	const basePath = "/archery"

	var wantOrigin string
	var gotOrigin string

	mux := http.NewServeMux()
	mux.HandleFunc(basePath+"/login/", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "csrftoken", Value: fakeCSRF, Path: "/"})
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<input type="hidden" name="csrfmiddlewaretoken" value="` + fakeCSRF + `">`))
	})
	mux.HandleFunc(basePath+"/authenticate/", func(w http.ResponseWriter, r *http.Request) {
		gotOrigin = r.Header.Get("Origin")
		if gotOrigin != wantOrigin || r.Header.Get("X-CSRFToken") != fakeCSRF {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("CSRF verification failed"))
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "sessionid", Value: fakeSession, Path: "/"})
		writeJSON(w, map[string]any{"status": 0, "msg": "ok", "data": nil})
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()
	parsed, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse test server URL: %v", err)
	}
	wantOrigin = parsed.Scheme + "://" + parsed.Host

	client, err := NewClient(Config{
		BaseURL:  srv.URL + basePath,
		Username: "tester",
		Password: "secret",
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	if err := client.EnsureSession(context.Background()); err != nil {
		t.Fatalf("EnsureSession with base path: %v", err)
	}
	if gotOrigin != wantOrigin {
		t.Fatalf("Origin = %q, want %q", gotOrigin, wantOrigin)
	}
}
