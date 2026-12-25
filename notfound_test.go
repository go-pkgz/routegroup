package routegroup_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/go-pkgz/routegroup"
)

func TestHTTPServerWithCustomNotFound(t *testing.T) {
	group := routegroup.New(http.NewServeMux())
	group.Use(testMiddleware)
	group.NotFoundHandler(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "Custom 404: Page not found!", http.StatusNotFound)
	})

	apiGroup := group.Mount("/api")
	apiGroup.HandleFunc("GET /test", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("test handler"))
	})

	testServer := httptest.NewServer(group)
	defer testServer.Close()

	t.Run("GET /api/test", func(t *testing.T) {
		resp, err := http.Get(testServer.URL + "/api/test")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("Expected status code %d, got %d", http.StatusOK, resp.StatusCode)
		}

		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if string(body) != "test handler" {
			t.Errorf("Expected body 'test handler', got '%s'", string(body))
		}
		if header := resp.Header.Get("X-Test-Middleware"); header != "true" {
			t.Errorf("Expected header X-Test-Middleware to be 'true', got '%s'", header)
		}
	})

	t.Run("GET /api/not-found", func(t *testing.T) {
		resp, err := http.Get(testServer.URL + "/api/not-found")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("body: %s", body)

		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("Expected status code %d, got %d", http.StatusNotFound, resp.StatusCode)
		}

		if header := resp.Header.Get("X-Test-Middleware"); header != "true" {
			t.Errorf("Expected header X-Test-Middleware to be 'true', got '%s'", header)
		}
		if string(body) != "Custom 404: Page not found!\n" {
			t.Errorf("Expected body 'Custom 404: Page not found!', got '%s'", string(body))
		}
	})

	t.Run("GET /not-found", func(t *testing.T) {
		resp, err := http.Get(testServer.URL + "/not-found")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("body: %s", body)

		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("Expected status code %d, got %d", http.StatusNotFound, resp.StatusCode)
		}
		if header := resp.Header.Get("X-Test-Middleware"); header != "true" {
			t.Errorf("Expected header X-Test-Middleware to be 'true', got '%s'", header)
		}
		if string(body) != "Custom 404: Page not found!\n" {
			t.Errorf("Expected body 'Custom 404: Page not found!', got '%s'", string(body))
		}
	})
}

func TestHTTPServerWithCustomNotFoundNon404Status(t *testing.T) {
	group := routegroup.New(http.NewServeMux())
	group.Use(testMiddleware)
	group.NotFoundHandler(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("Custom 404: Page not found!\n"))
	})

	apiGroup := group.Mount("/api")
	apiGroup.HandleFunc("GET /test", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("test handler"))
	})

	testServer := httptest.NewServer(group)
	defer testServer.Close()

	t.Run("GET /api/test", func(t *testing.T) {
		resp, err := http.Get(testServer.URL + "/api/test")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("Expected status code %d, got %d", http.StatusOK, resp.StatusCode)
		}
		if string(body) != "test handler" {
			t.Errorf("Expected body 'test handler', got '%s'", string(body))
		}
		if header := resp.Header.Get("X-Test-Middleware"); header != "true" {
			t.Errorf("Expected header X-Test-Middleware to be 'true', got '%s'", header)
		}
	})

	t.Run("GET /api/not-found", func(t *testing.T) {
		resp, err := http.Get(testServer.URL + "/api/not-found")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("body: %s", body)

		if resp.StatusCode != http.StatusServiceUnavailable {
			t.Errorf("Expected status code %d, got %d", http.StatusServiceUnavailable, resp.StatusCode)
		}
		if header := resp.Header.Get("X-Test-Middleware"); header != "true" {
			t.Errorf("Expected header X-Test-Middleware to be 'true', got '%s'", header)
		}
		if string(body) != "Custom 404: Page not found!\n" {
			t.Errorf("Expected body 'Custom 404: Page not found!', got '%s'", string(body))
		}
	})
}

func TestCustomNotFoundHandlerChange(t *testing.T) {
	group := routegroup.New(http.NewServeMux())
	group.NotFoundHandler(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "First handler", http.StatusNotFound)
	})

	group.NotFoundHandler(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "Second handler", http.StatusNotFound)
	})

	rec := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/not-found", http.NoBody)
	group.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("got %d, want %d", rec.Code, http.StatusNotFound)
	}
	if rec.Body.String() != "Second handler\n" {
		t.Errorf("got %q, want %q", rec.Body.String(), "Second handler\n")
	}
}

func TestDisableNotFoundHandlerAfterRouteRegistration(t *testing.T) {
	group := routegroup.New(http.NewServeMux())
	group.HandleFunc("/test", func(w http.ResponseWriter, _ *http.Request) {
		if _, err := w.Write([]byte("test")); err != nil {
			t.Fatal(err)
		}
	})
	group.DisableNotFoundHandler()

	rec := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/not-found", http.NoBody)
	group.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("got %d, want %d", rec.Code, http.StatusNotFound)
	}
	if rec.Body.String() != "404 page not found\n" {
		t.Errorf("got %q, want %q", rec.Body.String(), "404 page not found\n")
	}
}

func TestNotFoundHandlerOnMountedGroup(t *testing.T) {
	// test that NotFoundHandler sets handler on root when called on mounted group
	root := routegroup.New(http.NewServeMux())
	mounted := root.Mount("/api")

	// set NotFoundHandler on mounted group - should set it on root
	mounted.NotFoundHandler(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "Custom 404 from mounted", http.StatusNotFound)
	})

	// add a route to the mounted group
	mounted.HandleFunc("/test", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("test"))
	})

	testServer := httptest.NewServer(root)
	defer testServer.Close()

	// test that custom 404 works for non-matching routes
	resp, err := http.Get(testServer.URL + "/unknown")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("got status %d, want %d", resp.StatusCode, http.StatusNotFound)
	}
	if string(body) != "Custom 404 from mounted\n" {
		t.Errorf("got body %q, want %q", string(body), "Custom 404 from mounted\n")
	}
}

func TestStatusRecorderWith200Default(t *testing.T) {
	// test that statusRecorder correctly identifies handlers that return 200 without explicit WriteHeader
	group := routegroup.New(http.NewServeMux())

	// set custom NotFound handler
	group.NotFoundHandler(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "Custom 404", http.StatusNotFound)
	})

	// register a handler that returns 200 without calling WriteHeader explicitly
	// this is common practice - handlers often just call Write() which implicitly sets 200
	group.HandleFunc("GET /implicit200", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("success")) // no WriteHeader call, should be 200
	})

	testServer := httptest.NewServer(group)
	defer testServer.Close()

	// test that the handler works correctly and isn't mistaken for a 404
	resp, err := http.Get(testServer.URL + "/implicit200")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)

	// this should return 200 with "success" body
	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected status 200, got %d", resp.StatusCode)
	}

	if string(body) != "success" {
		t.Errorf("expected body 'success', got %q", string(body))
	}

	// verify it didn't trigger the custom 404 handler
	if string(body) == "Custom 404\n" {
		t.Error("custom 404 handler was incorrectly triggered for a valid 200 response")
	}
}

func TestCustomNotFoundVsMethodNotAllowed(t *testing.T) {
	// test demonstrates issue #27 - custom NotFound handler should not override 405 Method Not Allowed
	t.Run("without custom NotFound handler", func(t *testing.T) {
		group := routegroup.New(http.NewServeMux())

		// register a route for GET method only
		group.HandleFunc("GET /api/resource", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("GET response"))
		})

		testServer := httptest.NewServer(group)
		defer testServer.Close()

		// test POST to the same path - should return 405
		req, _ := http.NewRequest(http.MethodPost, testServer.URL+"/api/resource", http.NoBody)
		client := &http.Client{}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()

		body, _ := io.ReadAll(resp.Body)
		t.Logf("without custom NotFound: status=%d, body=%s", resp.StatusCode, body)

		// this should return 405 Method Not Allowed
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("expected status %d (Method Not Allowed), got %d", http.StatusMethodNotAllowed, resp.StatusCode)
		}

		// test that Allow header is present
		allowHeader := resp.Header.Get("Allow")
		if allowHeader == "" {
			t.Error("expected Allow header to be present for 405 response")
		} else {
			t.Logf("Allow header: %s", allowHeader)
		}
	})

	t.Run("with custom NotFound handler", func(t *testing.T) {
		group := routegroup.New(http.NewServeMux())

		// set custom NotFound handler
		group.NotFoundHandler(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "Custom 404: Not Found", http.StatusNotFound)
		})

		// register a route for GET method only
		group.HandleFunc("GET /api/resource", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("GET response"))
		})

		testServer := httptest.NewServer(group)
		defer testServer.Close()

		// test POST to the same path - should still return 405, not 404
		req, _ := http.NewRequest(http.MethodPost, testServer.URL+"/api/resource", http.NoBody)
		client := &http.Client{}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()

		body, _ := io.ReadAll(resp.Body)
		t.Logf("with custom NotFound: status=%d, body=%s", resp.StatusCode, body)

		// this should return 405 Method Not Allowed, but might return 404 if the issue exists
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("expected status %d (Method Not Allowed), got %d - custom NotFound handler incorrectly overrides 405",
				http.StatusMethodNotAllowed, resp.StatusCode)
		}

		// test that Allow header is present
		allowHeader := resp.Header.Get("Allow")
		if allowHeader == "" && resp.StatusCode == http.StatusMethodNotAllowed {
			t.Error("expected Allow header to be present for 405 response")
		} else if allowHeader != "" {
			t.Logf("Allow header: %s", allowHeader)
		}

		// verify the body is not the custom 404 message when it should be 405
		if resp.StatusCode == http.StatusNotFound && string(body) == "Custom 404: Not Found\n" {
			t.Error("custom NotFound handler was incorrectly called for a method mismatch (should be 405)")
		}
	})

	// additional test case: verify that actual 404 still uses custom handler
	t.Run("verify actual 404 uses custom handler", func(t *testing.T) {
		group := routegroup.New(http.NewServeMux())

		// set custom NotFound handler
		group.NotFoundHandler(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "Custom 404: Not Found", http.StatusNotFound)
		})

		// register a route for GET method
		group.HandleFunc("GET /api/resource", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("GET response"))
		})

		testServer := httptest.NewServer(group)
		defer testServer.Close()

		// test a completely non-existent path - should use custom 404
		resp, err := http.Get(testServer.URL + "/api/nonexistent")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()

		body, _ := io.ReadAll(resp.Body)
		t.Logf("actual 404: status=%d, body=%s", resp.StatusCode, body)

		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("expected status %d, got %d", http.StatusNotFound, resp.StatusCode)
		}

		// verify custom 404 message is used
		if string(body) != "Custom 404: Not Found\n" {
			t.Errorf("expected custom 404 body, got %q", string(body))
		}
	})
}

func TestCustomNotFoundPreservesCleanupRedirect(t *testing.T) {
	tests := []struct {
		name string
		path string
	}{
		{name: "dot segments", path: "/a/../x"},
		{name: "repeated slashes", path: "/a//x"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			makeBundle := func(customNotFound bool) *routegroup.Bundle {
				bundle := routegroup.New(http.NewServeMux())
				bundle.HandleFunc("GET /x", func(http.ResponseWriter, *http.Request) {})
				bundle.HandleFunc("GET /a/x", func(http.ResponseWriter, *http.Request) {})
				if customNotFound {
					bundle.NotFoundHandler(func(w http.ResponseWriter, _ *http.Request) {
						http.Error(w, "custom not found", http.StatusNotFound)
					})
				}
				return bundle
			}

			baseline := httptest.NewRecorder()
			makeBundle(false).ServeHTTP(baseline, httptest.NewRequest(http.MethodPost, tt.path, http.NoBody))
			if baseline.Code < http.StatusMultipleChoices || baseline.Code >= http.StatusBadRequest {
				t.Fatalf("baseline status = %d, want redirect", baseline.Code)
			}

			withCustomNotFound := httptest.NewRecorder()
			makeBundle(true).ServeHTTP(withCustomNotFound, httptest.NewRequest(http.MethodPost, tt.path, http.NoBody))

			if withCustomNotFound.Code != baseline.Code {
				t.Errorf("status = %d, want baseline status %d", withCustomNotFound.Code, baseline.Code)
			}
			if got, want := withCustomNotFound.Header().Get("Location"), baseline.Header().Get("Location"); got != want {
				t.Errorf("Location = %q, want baseline Location %q", got, want)
			}
		})
	}
}

func TestCustomNotFoundAfterPathRewrite(t *testing.T) {
	bundle := routegroup.New(http.NewServeMux())
	bundle.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.URL.Path = strings.TrimSuffix(r.URL.Path, "/")
			next.ServeHTTP(w, r)
		})
	})
	bundle.NotFoundHandler(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "custom not found", http.StatusNotFound)
	})

	called := 0
	bundle.HandleFunc("POST /orders", func(w http.ResponseWriter, _ *http.Request) {
		called++
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("created"))
	})

	rec := httptest.NewRecorder()
	bundle.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/orders/", http.NoBody))

	if called != 1 {
		t.Errorf("handler called %d times, want 1", called)
	}
	if rec.Code != http.StatusCreated {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusCreated)
	}
	if rec.Body.String() != "created" {
		t.Errorf("body = %q, want %q", rec.Body.String(), "created")
	}
}

// regression: a matched path rewritten to an unregistered one by a root middleware must reach the custom handler
func TestCustomNotFoundAfterRewriteToUnmatchedPath(t *testing.T) {
	bundle := routegroup.New(http.NewServeMux())
	afterPattern := "unset"
	bundle.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.URL.Path = "/moved" + r.URL.Path
			next.ServeHTTP(w, r)
			afterPattern = r.Pattern
		})
	})
	notFoundPattern := "unset"
	bundle.NotFoundHandler(func(w http.ResponseWriter, r *http.Request) {
		notFoundPattern = r.Pattern
		http.Error(w, "custom not found", http.StatusNotFound)
	})

	called := 0
	bundle.HandleFunc("GET /original", func(w http.ResponseWriter, _ *http.Request) {
		called++
		w.WriteHeader(http.StatusOK)
	})

	rec := httptest.NewRecorder()
	bundle.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/original", http.NoBody))

	if notFoundPattern != "" {
		t.Errorf("custom handler saw pattern %q, want empty", notFoundPattern)
	}
	if afterPattern != "" {
		t.Errorf("middleware saw pattern %q after next, want empty", afterPattern)
	}
	if called != 0 {
		t.Errorf("handler called %d times, want 0", called)
	}
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
	if rec.Body.String() != "custom not found\n" {
		t.Errorf("body = %q, want %q", rec.Body.String(), "custom not found\n")
	}
}

func TestCustomNotFoundPreservesOuterPathValues(t *testing.T) {
	bundle := routegroup.New(http.NewServeMux())
	bundle.NotFoundHandler(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(r.PathValue("rest")))
	})

	outer := http.NewServeMux()
	outer.Handle("/app/{rest...}", bundle)

	rec := httptest.NewRecorder()
	outer.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app/missing/page", http.NoBody))

	if rec.Body.String() != "missing/page" {
		t.Errorf("path value = %q, want %q", rec.Body.String(), "missing/page")
	}
}

func TestCustomNotFoundKeepsOuterPattern(t *testing.T) {
	inner := routegroup.New(http.NewServeMux())
	inner.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/app/rewritten" {
				r.URL.Path = "/app/nowhere"
			}
			next.ServeHTTP(w, r)
		})
	})
	inner.NotFoundHandler(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(r.Pattern)) })
	inner.HandleFunc("GET /app/rewritten", func(http.ResponseWriter, *http.Request) {})

	outer := routegroup.New(http.NewServeMux())
	outer.Handle("/app/", inner)

	for _, path := range []string{"/app/missing", "/app/rewritten"} {
		rec := httptest.NewRecorder()
		outer.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, http.NoBody))
		if rec.Body.String() != "/app/" {
			t.Errorf("%s: custom handler saw pattern %q, want %q", path, rec.Body.String(), "/app/")
		}
	}
}

// a handler passes its request to the same router again, to a path without a route
func TestNotFoundOnSecondPass(t *testing.T) {
	for _, custom := range []bool{false, true} {
		t.Run(fmt.Sprintf("custom handler %v", custom), func(t *testing.T) {
			var seen []string
			router := routegroup.New(http.NewServeMux())
			if custom {
				router.NotFoundHandler(func(_ http.ResponseWriter, r *http.Request) { seen = append(seen, r.Pattern) })
			}
			router.HandleFunc("GET /page/{id}", func(w http.ResponseWriter, r *http.Request) {
				r.URL.Path = "/missing"
				router.ServeHTTP(w, r)
				if r.Pattern != "GET /page/{id}" || r.PathValue("id") != "42" {
					t.Errorf("the passed request is changed: pattern %q, id %q", r.Pattern, r.PathValue("id"))
				}
			})
			router.Handle("/v1/", http.StripPrefix("/v1", router))

			for _, path := range []string{"/page/42", "/v1/missing"} {
				router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, http.NoBody))
			}
			if want := []string{"GET /page/{id}", "/v1/"}; custom && !slices.Equal(seen, want) {
				t.Errorf("custom handler saw patterns %q, want %q", seen, want)
			}
		})
	}
}

// regression: with the request context replaced, the custom handler saw the route the path was rewritten away from
func TestCustomNotFoundAfterRewriteWithReplacedContext(t *testing.T) {
	router := routegroup.New(http.NewServeMux())
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r = r.Clone(context.Background())
			r.URL.Path = "/missing"
			next.ServeHTTP(w, r)
		})
	})
	seen := "unset"
	router.NotFoundHandler(func(_ http.ResponseWriter, r *http.Request) { seen = r.Pattern })
	router.HandleFunc("GET /original", func(http.ResponseWriter, *http.Request) {})

	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/original", http.NoBody))
	if seen != "" {
		t.Errorf("custom handler saw pattern %q, want empty", seen)
	}
}

// regression: a miss in a nested router cleared the pattern and the path values an outer middleware reads after next
func TestNestedRouterKeepsOuterMatch(t *testing.T) {
	inner := routegroup.New(http.NewServeMux())
	inner.HandleFunc("GET /app/{name}/known", func(http.ResponseWriter, *http.Request) {})

	var pattern, name string
	outer := routegroup.New(http.NewServeMux())
	outer.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r)
			pattern, name = r.Pattern, r.PathValue("name")
		})
	})
	outer.Handle("/app/{name}/", inner)

	tests := []struct {
		name, method, path string
		status             int
	}{
		{"matched", http.MethodGet, "/app/blog/known", http.StatusOK},
		{"not found", http.MethodGet, "/app/blog/missing", http.StatusNotFound},
		{"method not allowed", http.MethodPost, "/app/blog/known", http.StatusMethodNotAllowed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			outer.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, http.NoBody))
			if rec.Code != tt.status {
				t.Errorf("status = %d, want %d", rec.Code, tt.status)
			}
			if pattern != "/app/{name}/" || name != "blog" {
				t.Errorf("outer middleware saw pattern %q and name %q, want %q and %q", pattern, name, "/app/{name}/", "blog")
			}
		})
	}
}

// regression: a request rewritten into a route lost its match when its handler passed it to the router again
func TestNotFoundOnSecondPassAfterRewrite(t *testing.T) {
	router := routegroup.New(http.NewServeMux())
	router.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.URL.Path = strings.TrimSuffix(r.URL.Path, "/")
			next.ServeHTTP(w, r)
		})
	})
	called := false
	router.HandleFunc("GET /page/{id}", func(w http.ResponseWriter, r *http.Request) {
		called = true
		r.URL.Path = "/missing"
		router.ServeHTTP(w, r)
		if r.Pattern != "GET /page/{id}" || r.PathValue("id") != "42" {
			t.Errorf("the passed request is changed: pattern %q, id %q", r.Pattern, r.PathValue("id"))
		}
	})

	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/page/42/", http.NoBody))
	if !called {
		t.Error("handler was not called")
	}
}
