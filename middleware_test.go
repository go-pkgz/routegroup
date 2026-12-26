package routegroup_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/go-pkgz/routegroup"
)

func TestMiddlewareCanAccessPathValues(t *testing.T) {
	tests := []struct {
		name        string
		mounts      []string
		pattern     string
		requestPath string
		wantHeaders map[string]string
	}{
		{
			name:        "root middleware before routing",
			pattern:     "GET /users/{id}",
			requestPath: "/users/123",
			wantHeaders: map[string]string{
				"X-Middleware-Pattern": "GET /users/{id}",
				"X-Middleware-ID":      "",
				"X-Handler-ID":         "123",
			},
		},
		{
			name:        "mounted group with path params",
			mounts:      []string{"/api"},
			pattern:     "GET /users/{user}/posts/{id}",
			requestPath: "/api/users/john/posts/456",
			wantHeaders: map[string]string{"X-Middleware-ID": "456", "X-Middleware-User": "john", "X-Handler-ID": "456"},
		},
		{
			name:        "nested mounted groups with params",
			mounts:      []string{"/v1", "/users"},
			pattern:     "GET /{id}/{action}",
			requestPath: "/v1/users/789/edit",
			wantHeaders: map[string]string{"X-Middleware-ID": "789", "X-Middleware-Action": "edit", "X-Handler-ID": "789"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := routegroup.New(http.NewServeMux())
			group := router
			for _, mount := range tt.mounts {
				group = group.Mount(mount)
			}
			group.Use(func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Add("X-Middleware-Pattern", r.Pattern)
					w.Header().Add("X-Middleware-ID", r.PathValue("id"))
					w.Header().Add("X-Middleware-User", r.PathValue("user"))
					w.Header().Add("X-Middleware-Action", r.PathValue("action"))
					next.ServeHTTP(w, r)
				})
			})
			group.HandleFunc(tt.pattern, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Add("X-Handler-ID", r.PathValue("id"))
				w.WriteHeader(http.StatusOK)
			})

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.requestPath, http.NoBody))
			if rec.Code != http.StatusOK {
				t.Errorf("status = %d, want 200", rec.Code)
			}
			for header, want := range tt.wantHeaders {
				if got := rec.Header().Values(header); len(got) != 1 || got[0] != want {
					t.Errorf("%s = %q, want %q", header, got, want)
				}
			}
		})
	}
}

func TestMiddlewareAbortChain(t *testing.T) {
	// test that middleware can stop the chain by not calling next.ServeHTTP()
	// this is critical for auth/security middleware

	t.Run("auth middleware aborts on unauthorized", func(t *testing.T) {
		handlerCalled := false
		middleware2Called := false

		rtr := routegroup.New(http.NewServeMux())

		// first middleware - auth check that aborts
		rtr.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Auth-Checked", "true")

				if r.Header.Get("Authorization") == "" {
					// abort chain - don't call next
					w.WriteHeader(http.StatusUnauthorized)
					_, _ = w.Write([]byte("unauthorized"))
					return
				}
				next.ServeHTTP(w, r)
			})
		})

		// second middleware - should not be called if first aborts
		rtr.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				middleware2Called = true
				w.Header().Set("X-Middleware2", "called")
				next.ServeHTTP(w, r)
			})
		})

		rtr.HandleFunc("GET /protected", func(w http.ResponseWriter, r *http.Request) {
			handlerCalled = true
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("protected content"))
		})

		// test unauthorized request
		req, _ := http.NewRequest(http.MethodGet, "/protected", http.NoBody)
		rec := httptest.NewRecorder()

		rtr.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Errorf("expected 401, got %d", rec.Code)
		}
		if rec.Body.String() != "unauthorized" {
			t.Errorf("expected 'unauthorized', got %q", rec.Body.String())
		}
		if handlerCalled {
			t.Error("handler should not be called when middleware aborts")
		}
		if middleware2Called {
			t.Error("second middleware should not be called when first aborts")
		}
		if rec.Header().Get("X-Auth-Checked") != "true" {
			t.Error("first middleware should have run")
		}
		if rec.Header().Get("X-Middleware2") != "" {
			t.Error("second middleware should not have set header")
		}
	})

	t.Run("middleware abort with mounted groups", func(t *testing.T) {
		handlerCalled := false

		rtr := routegroup.New(http.NewServeMux())

		// root middleware - always passes
		rtr.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Root", "passed")
				next.ServeHTTP(w, r)
			})
		})

		api := rtr.Mount("/api")

		// api middleware - aborts on missing API key
		api.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-API-Check", "true")

				if r.Header.Get("X-API-Key") == "" {
					w.WriteHeader(http.StatusForbidden)
					_, _ = w.Write([]byte("API key required"))
					return // abort
				}
				next.ServeHTTP(w, r)
			})
		})

		api.HandleFunc("GET /data", func(w http.ResponseWriter, r *http.Request) {
			handlerCalled = true
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("data"))
		})

		// test without API key
		req, _ := http.NewRequest(http.MethodGet, "/api/data", http.NoBody)
		rec := httptest.NewRecorder()

		rtr.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Errorf("expected 403, got %d", rec.Code)
		}
		if rec.Body.String() != "API key required" {
			t.Errorf("expected 'API key required', got %q", rec.Body.String())
		}
		if handlerCalled {
			t.Error("handler should not be called when middleware aborts")
		}
		// root middleware should have run
		if rec.Header().Get("X-Root") != "passed" {
			t.Error("root middleware should have run")
		}
		// api middleware should have run and aborted
		if rec.Header().Get("X-API-Check") != "true" {
			t.Error("API middleware should have run")
		}
	})

	t.Run("middleware chain continues with authorization", func(t *testing.T) {
		handlerCalled := false

		rtr := routegroup.New(http.NewServeMux())

		// auth middleware that passes with correct header
		rtr.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Auth-Checked", "true")

				if r.Header.Get("Authorization") == "" {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				next.ServeHTTP(w, r)
			})
		})

		// second middleware
		rtr.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Middleware2", "called")
				next.ServeHTTP(w, r)
			})
		})

		rtr.HandleFunc("GET /protected", func(w http.ResponseWriter, r *http.Request) {
			handlerCalled = true
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("protected content"))
		})

		// test authorized request
		req, _ := http.NewRequest(http.MethodGet, "/protected", http.NoBody)
		req.Header.Set("Authorization", "Bearer token")
		rec := httptest.NewRecorder()

		rtr.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Errorf("expected 200, got %d", rec.Code)
		}
		if rec.Body.String() != "protected content" {
			t.Errorf("expected 'protected content', got %q", rec.Body.String())
		}
		if !handlerCalled {
			t.Error("handler should be called with authorization")
		}
		if rec.Header().Get("X-Auth-Checked") != "true" {
			t.Error("auth middleware should have run")
		}
		if rec.Header().Get("X-Middleware2") != "called" {
			t.Error("second middleware should have run")
		}
	})
}

func TestWithMethodMiddlewareCounting(t *testing.T) {
	mark := func(name string) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Add("X-MW-Order", name)
				next.ServeHTTP(w, r)
			})
		}
	}
	handler := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Add("X-MW-Order", "handler")
		w.WriteHeader(http.StatusOK)
	}

	router := routegroup.New(http.NewServeMux())
	router.Use(mark("root"))
	router.With(mark("early")).HandleFunc("GET /early", handler) // no routes on the root yet
	router.HandleFunc("GET /plain", handler)
	router.With(mark("with")).HandleFunc("GET /test", handler)
	router.With(mark("first"), mark("second"), mark("third")).HandleFunc("GET /several", handler)
	router.With(mark("with1")).With(mark("with2")).HandleFunc("GET /nested", handler)

	api := router.Mount("/api")
	api.Use(mark("api"))
	api.With(mark("api-early")).HandleFunc("GET /early", handler)
	api.HandleFunc("GET /plain", handler)
	api.With(mark("api-with")).HandleFunc("GET /data", handler)

	for _, tt := range []struct {
		path string
		want []string
	}{
		{"/early", []string{"root", "early", "handler"}},
		{"/plain", []string{"root", "handler"}},
		{"/test", []string{"root", "with", "handler"}},
		{"/several", []string{"root", "first", "second", "third", "handler"}},
		{"/nested", []string{"root", "with1", "with2", "handler"}},
		{"/api/early", []string{"root", "api", "api-early", "handler"}},
		{"/api/plain", []string{"root", "api", "handler"}},
		{"/api/data", []string{"root", "api", "api-with", "handler"}},
	} {
		t.Run("GET "+tt.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, http.NoBody))
			if got := rec.Header().Values("X-MW-Order"); !slices.Equal(got, tt.want) {
				t.Errorf("calls = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestResponseWriterInterception(t *testing.T) {
	// test that middlewares can intercept and modify responses
	// this is critical for logging, metrics, response manipulation

	t.Run("middleware can capture status code", func(t *testing.T) {
		var capturedStatus int

		rtr := routegroup.New(http.NewServeMux())

		// status capturing middleware
		rtr.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				// wrap response writer to capture status
				wrapped := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
				next.ServeHTTP(wrapped, r)
				capturedStatus = wrapped.status
			})
		})

		rtr.HandleFunc("GET /success", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte("created"))
		})

		rtr.HandleFunc("GET /error", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("error"))
		})

		// test success response
		req1, _ := http.NewRequest(http.MethodGet, "/success", http.NoBody)
		rec1 := httptest.NewRecorder()
		rtr.ServeHTTP(rec1, req1)

		if capturedStatus != http.StatusCreated {
			t.Errorf("captured status = %d, want %d", capturedStatus, http.StatusCreated)
		}
		if rec1.Code != http.StatusCreated {
			t.Errorf("response status = %d, want %d", rec1.Code, http.StatusCreated)
		}

		// test error response
		req2, _ := http.NewRequest(http.MethodGet, "/error", http.NoBody)
		rec2 := httptest.NewRecorder()
		rtr.ServeHTTP(rec2, req2)

		if capturedStatus != http.StatusInternalServerError {
			t.Errorf("captured status = %d, want %d", capturedStatus, http.StatusInternalServerError)
		}
	})

	t.Run("middleware can modify response body", func(t *testing.T) {
		rtr := routegroup.New(http.NewServeMux())

		// response modifying middleware
		rtr.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				// capture response in buffer
				buf := &responseBuffer{ResponseWriter: w, buffer: []byte{}}
				next.ServeHTTP(buf, r)

				// modify and write actual response
				modified := append([]byte("PREFIX:"), buf.buffer...)
				_, _ = w.Write(modified)
			})
		})

		rtr.HandleFunc("GET /test", func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("original"))
		})

		req, _ := http.NewRequest(http.MethodGet, "/test", http.NoBody)
		rec := httptest.NewRecorder()
		rtr.ServeHTTP(rec, req)

		if body := rec.Body.String(); body != "PREFIX:original" {
			t.Errorf("body = %q, want %q", body, "PREFIX:original")
		}
	})

	t.Run("multiple middlewares can wrap response writer", func(t *testing.T) {
		var statuses []int

		rtr := routegroup.New(http.NewServeMux())

		// first middleware - captures status
		rtr.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				wrapped := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
				next.ServeHTTP(wrapped, r)
				statuses = append(statuses, wrapped.status)
			})
		})

		// second middleware - also captures status
		rtr.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				wrapped := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
				next.ServeHTTP(wrapped, r)
				statuses = append(statuses, wrapped.status)
			})
		})

		rtr.HandleFunc("GET /test", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusAccepted)
		})

		req, _ := http.NewRequest(http.MethodGet, "/test", http.NoBody)
		rec := httptest.NewRecorder()

		statuses = nil
		rtr.ServeHTTP(rec, req)

		// both middlewares should capture the same status
		if len(statuses) != 2 {
			t.Errorf("expected 2 status captures, got %d", len(statuses))
		}
		if len(statuses) == 2 {
			if statuses[0] != http.StatusAccepted {
				t.Errorf("first middleware captured %d, want %d", statuses[0], http.StatusAccepted)
			}
			if statuses[1] != http.StatusAccepted {
				t.Errorf("second middleware captured %d, want %d", statuses[1], http.StatusAccepted)
			}
		}
	})
}

// statusRecorder wraps ResponseWriter to capture status code
type statusRecorder struct {
	http.ResponseWriter
	status  int
	written bool
}

func (r *statusRecorder) WriteHeader(status int) {
	if !r.written {
		r.status = status
		r.written = true
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if !r.written {
		r.written = true
		// status remains default (200) if WriteHeader wasn't called
	}
	return r.ResponseWriter.Write(b)
}

// responseBuffer captures response body
type responseBuffer struct {
	http.ResponseWriter
	buffer []byte
}

func (b *responseBuffer) Write(data []byte) (int, error) {
	b.buffer = append(b.buffer, data...)
	return len(data), nil
}

func TestContextPropagation(t *testing.T) {
	// test that context values propagate through middleware chain
	// this is critical for request IDs, user auth, tracing, etc.

	type contextKey string
	const (
		requestIDKey contextKey = "requestID"
		userIDKey    contextKey = "userID"
		traceKey     contextKey = "trace"
	)

	t.Run("context values propagate through chain", func(t *testing.T) {
		rtr := routegroup.New(http.NewServeMux())

		// first middleware - adds request ID
		rtr.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ctx := context.WithValue(r.Context(), requestIDKey, "req-123")
				next.ServeHTTP(w, r.WithContext(ctx))
			})
		})

		// second middleware - adds user ID and verifies request ID
		rtr.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				// verify request ID from first middleware
				if reqID := r.Context().Value(requestIDKey); reqID != "req-123" {
					t.Errorf("middleware 2: requestID = %v, want 'req-123'", reqID)
				}

				ctx := context.WithValue(r.Context(), userIDKey, "user-456")
				next.ServeHTTP(w, r.WithContext(ctx))
			})
		})

		// handler - verifies both values
		rtr.HandleFunc("GET /test", func(w http.ResponseWriter, r *http.Request) {
			reqID := r.Context().Value(requestIDKey)
			userID := r.Context().Value(userIDKey)

			if reqID != "req-123" {
				t.Errorf("handler: requestID = %v, want 'req-123'", reqID)
			}
			if userID != "user-456" {
				t.Errorf("handler: userID = %v, want 'user-456'", userID)
			}

			w.WriteHeader(http.StatusOK)
		})

		req, _ := http.NewRequest(http.MethodGet, "/test", http.NoBody)
		rec := httptest.NewRecorder()
		rtr.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
		}
	})

	t.Run("context cancellation stops chain", func(t *testing.T) {
		handlerCalled := false
		middleware2Called := false

		rtr := routegroup.New(http.NewServeMux())

		// first middleware - cancels context
		rtr.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ctx, cancel := context.WithCancel(r.Context())
				cancel() // immediately cancel

				// check if context is done before calling next
				select {
				case <-ctx.Done():
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				default:
					next.ServeHTTP(w, r.WithContext(ctx))
				}
			})
		})

		// second middleware - should not be called
		rtr.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				middleware2Called = true
				next.ServeHTTP(w, r)
			})
		})

		rtr.HandleFunc("GET /test", func(w http.ResponseWriter, r *http.Request) {
			handlerCalled = true
			w.WriteHeader(http.StatusOK)
		})

		req, _ := http.NewRequest(http.MethodGet, "/test", http.NoBody)
		rec := httptest.NewRecorder()
		rtr.ServeHTTP(rec, req)

		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
		}
		if middleware2Called {
			t.Error("middleware 2 should not be called after context cancellation")
		}
		if handlerCalled {
			t.Error("handler should not be called after context cancellation")
		}
	})

	t.Run("context values work with mounted groups", func(t *testing.T) {
		rtr := routegroup.New(http.NewServeMux())

		// root middleware - adds trace ID
		rtr.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ctx := context.WithValue(r.Context(), traceKey, "trace-root")
				next.ServeHTTP(w, r.WithContext(ctx))
			})
		})

		api := rtr.Mount("/api")

		// api middleware - adds request ID and checks trace
		api.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				// verify trace from root
				if trace := r.Context().Value(traceKey); trace != "trace-root" {
					t.Errorf("api middleware: trace = %v, want 'trace-root'", trace)
				}

				ctx := context.WithValue(r.Context(), requestIDKey, "req-api")
				next.ServeHTTP(w, r.WithContext(ctx))
			})
		})

		api.HandleFunc("GET /data", func(w http.ResponseWriter, r *http.Request) {
			trace := r.Context().Value(traceKey)
			reqID := r.Context().Value(requestIDKey)

			if trace != "trace-root" {
				t.Errorf("handler: trace = %v, want 'trace-root'", trace)
			}
			if reqID != "req-api" {
				t.Errorf("handler: requestID = %v, want 'req-api'", reqID)
			}

			w.WriteHeader(http.StatusOK)
		})

		req, _ := http.NewRequest(http.MethodGet, "/api/data", http.NoBody)
		rec := httptest.NewRecorder()
		rtr.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
		}
	})
}

func TestMiddlewareModifiesRequest(t *testing.T) {
	// test that middlewares can modify request properties
	// this is critical for adding headers, modifying paths, etc.

	t.Run("middleware can add and modify headers", func(t *testing.T) {
		var capturedHeaders http.Header

		rtr := routegroup.New(http.NewServeMux())

		// first middleware - adds header
		rtr.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r.Header.Set("X-Request-ID", "req-123")
				r.Header.Set("X-Custom", "value1")
				next.ServeHTTP(w, r)
			})
		})

		// second middleware - modifies header
		rtr.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				// verify first middleware's header
				if reqID := r.Header.Get("X-Request-ID"); reqID != "req-123" {
					t.Errorf("middleware 2: X-Request-ID = %q, want 'req-123'", reqID)
				}

				// modify existing header
				r.Header.Set("X-Custom", "value2")
				r.Header.Set("X-Middleware-2", "processed")
				next.ServeHTTP(w, r)
			})
		})

		rtr.HandleFunc("GET /test", func(w http.ResponseWriter, r *http.Request) {
			capturedHeaders = r.Header.Clone()
			w.WriteHeader(http.StatusOK)
		})

		req, _ := http.NewRequest(http.MethodGet, "/test", http.NoBody)
		req.Header.Set("X-Original", "client-value")
		rec := httptest.NewRecorder()

		rtr.ServeHTTP(rec, req)

		// verify headers in handler
		if capturedHeaders.Get("X-Original") != "client-value" {
			t.Errorf("X-Original = %q, want 'client-value'", capturedHeaders.Get("X-Original"))
		}
		if capturedHeaders.Get("X-Request-ID") != "req-123" {
			t.Errorf("X-Request-ID = %q, want 'req-123'", capturedHeaders.Get("X-Request-ID"))
		}
		if capturedHeaders.Get("X-Custom") != "value2" {
			t.Errorf("X-Custom = %q, want 'value2' (should be modified)", capturedHeaders.Get("X-Custom"))
		}
		if capturedHeaders.Get("X-Middleware-2") != "processed" {
			t.Errorf("X-Middleware-2 = %q, want 'processed'", capturedHeaders.Get("X-Middleware-2"))
		}
	})

	t.Run("middleware can modify URL path", func(t *testing.T) {
		var capturedPath string

		rtr := routegroup.New(http.NewServeMux())

		// middleware that modifies URL
		rtr.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				// create a new URL with modified path
				newURL := *r.URL
				newURL.Path = "/modified" + r.URL.Path

				// create new request with modified URL
				r2 := r.Clone(r.Context())
				r2.URL = &newURL

				next.ServeHTTP(w, r2)
			})
		})

		// register handler for modified path
		rtr.HandleFunc("GET /modified/original", func(w http.ResponseWriter, r *http.Request) {
			capturedPath = r.URL.Path
			w.WriteHeader(http.StatusOK)
		})

		req, _ := http.NewRequest(http.MethodGet, "/original", http.NoBody)
		rec := httptest.NewRecorder()

		rtr.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		if capturedPath != "/modified/original" {
			t.Errorf("captured path = %q, want '/modified/original'", capturedPath)
		}
	})

	t.Run("middleware modifications work with mounted groups", func(t *testing.T) {
		var handlerHeaders http.Header

		rtr := routegroup.New(http.NewServeMux())

		// root middleware - adds base header
		rtr.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r.Header.Set("X-Root", "root-value")
				next.ServeHTTP(w, r)
			})
		})

		api := rtr.Mount("/api")

		// api middleware - adds API header
		api.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				// verify root header exists
				if root := r.Header.Get("X-Root"); root != "root-value" {
					t.Errorf("api middleware: X-Root = %q, want 'root-value'", root)
				}

				r.Header.Set("X-API", "api-value")
				r.Header.Set("X-API-Version", "v1")
				next.ServeHTTP(w, r)
			})
		})

		api.HandleFunc("GET /data", func(w http.ResponseWriter, r *http.Request) {
			handlerHeaders = r.Header.Clone()
			w.WriteHeader(http.StatusOK)
		})

		req, _ := http.NewRequest(http.MethodGet, "/api/data", http.NoBody)
		rec := httptest.NewRecorder()

		rtr.ServeHTTP(rec, req)

		// verify all headers made it to handler
		if handlerHeaders.Get("X-Root") != "root-value" {
			t.Errorf("X-Root = %q, want 'root-value'", handlerHeaders.Get("X-Root"))
		}
		if handlerHeaders.Get("X-API") != "api-value" {
			t.Errorf("X-API = %q, want 'api-value'", handlerHeaders.Get("X-API"))
		}
		if handlerHeaders.Get("X-API-Version") != "v1" {
			t.Errorf("X-API-Version = %q, want 'v1'", handlerHeaders.Get("X-API-Version"))
		}
	})
}

// regression: root middlewares ran twice and saw an empty r.Pattern, issue #24
func TestRequestPatternAndMiddlewareCallCount(t *testing.T) {
	tests := []struct {
		name, base, pattern, path string
		twoMiddlewares            bool
		wantPatterns              []string
		wantBody                  string
	}{
		{
			name: "root group with path params", pattern: "GET /a/{id}", path: "/a/123",
			wantPatterns: []string{"m1:GET /a/{id}"}, wantBody: "id: 123",
		},
		{
			name: "mounted group with path params", base: "/b", pattern: "GET /{id}", path: "/b/456",
			wantPatterns: []string{"m1:GET /b/{id}"}, wantBody: "id: 456",
		},
		{
			name: "multiple middlewares see pattern", pattern: "GET /test/{id}", path: "/test/789", twoMiddlewares: true,
			wantPatterns: []string{"m1:GET /test/{id}", "m2:GET /test/{id}"}, wantBody: "id: 789",
		},
		{
			name: "route without path params", pattern: "GET /static", path: "/static",
			wantPatterns: []string{"m1:GET /static"}, wantBody: "static",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var patterns []string
			observe := func(name string) func(http.Handler) http.Handler {
				return func(next http.Handler) http.Handler {
					return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						before := r.Pattern
						patterns = append(patterns, name+":"+before)
						if r.URL.Path != tt.path {
							t.Errorf("%s: path = %q, want %q", name, r.URL.Path, tt.path)
						}
						next.ServeHTTP(w, r)
						if r.Pattern != before {
							t.Errorf("%s: pattern changed from %q to %q", name, before, r.Pattern)
						}
					})
				}
			}

			router := routegroup.New(http.NewServeMux())
			if tt.twoMiddlewares {
				router.Use(observe("m1"), observe("m2"))
			} else {
				router.Use(observe("m1"))
			}
			group := router
			if tt.base != "" {
				group = router.Mount(tt.base)
			}
			group.HandleFunc(tt.pattern, func(w http.ResponseWriter, r *http.Request) {
				body := "static"
				if id := r.PathValue("id"); id != "" {
					body = "id: " + id
				}
				_, _ = w.Write([]byte(body))
			})

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, http.NoBody))
			if !slices.Equal(patterns, tt.wantPatterns) {
				t.Errorf("patterns = %q, want %q", patterns, tt.wantPatterns)
			}
			if rec.Code != http.StatusOK || rec.Body.String() != tt.wantBody {
				t.Errorf("got %d %q, want 200 %q", rec.Code, rec.Body.String(), tt.wantBody)
			}
		})
	}
}

// TestMiddlewareStateSharedByRequests verifies that a middleware is built once, on the root bundle as on a group,
// so what it creates when it wraps the next handler is shared by all requests.
func TestMiddlewareStateSharedByRequests(t *testing.T) {
	// allows a single request, counted in a variable made when the middleware wraps the next handler
	allowOne := func(next http.Handler) http.Handler {
		var count atomic.Int32
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if count.Add(1) > 1 {
				http.Error(w, "too many", http.StatusTooManyRequests)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	get := func(h http.Handler) int {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/test", http.NoBody))
		return rec.Code
	}
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }

	root := routegroup.New(http.NewServeMux())
	root.Use(allowOne)
	root.HandleFunc("GET /test", ok)

	withGroup := routegroup.New(http.NewServeMux())
	group := withGroup.Group()
	group.Use(allowOne)
	group.HandleFunc("GET /test", ok)

	for name, h := range map[string]http.Handler{"root": root, "group": withGroup} {
		t.Run(name, func(t *testing.T) {
			if code := get(h); code != http.StatusOK {
				t.Errorf("first request: status = %d, want %d", code, http.StatusOK)
			}
			if code := get(h); code != http.StatusTooManyRequests {
				t.Errorf("second request: status = %d, want %d", code, http.StatusTooManyRequests)
			}
		})
	}

	t.Run("root middleware added after a request", func(t *testing.T) {
		router := routegroup.New(http.NewServeMux())
		router.Group().HandleFunc("GET /test", ok)
		if code := get(router); code != http.StatusOK {
			t.Errorf("before Use: status = %d, want %d", code, http.StatusOK)
		}
		router.Use(func(http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
		})
		if code := get(router); code != http.StatusTeapot {
			t.Errorf("after Use: status = %d, want %d", code, http.StatusTeapot)
		}
	})
}

// TestRequestIsolation verifies that the original request passed to ServeHTTP
// is not modified, ensuring proper isolation through shallow copy.
func TestRequestIsolation(t *testing.T) {
	t.Run("original request not modified", func(t *testing.T) {
		router := routegroup.New(http.NewServeMux())

		var middlewareRequest *http.Request

		// middleware that captures the request object
		router.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				middlewareRequest = r
				next.ServeHTTP(w, r)
			})
		})

		router.HandleFunc("GET /test/{id}", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})

		// create the original request
		originalRequest, err := http.NewRequest(http.MethodGet, "/test/123", http.NoBody)
		if err != nil {
			t.Fatal(err)
		}

		// save original state
		originalPattern := originalRequest.Pattern

		// make the request
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, originalRequest)

		// verify the original request was not modified
		if originalRequest.Pattern != originalPattern {
			t.Errorf("original request was modified: Pattern changed from %q to %q",
				originalPattern, originalRequest.Pattern)
		}

		// verify middleware received a different request object (shallow copy)
		if middlewareRequest == originalRequest {
			t.Error("middleware received the same request object (expected a copy)")
		}

		// verify middleware's request has the pattern set
		if middlewareRequest.Pattern == "" {
			t.Error("middleware's request should have Pattern set")
		}
	})

	t.Run("isolation with 404", func(t *testing.T) {
		router := routegroup.New(http.NewServeMux())

		router.NotFoundHandler(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		})

		router.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Middleware", "ran")
				next.ServeHTTP(w, r)
			})
		})

		originalRequest, err := http.NewRequest(http.MethodGet, "/non-existent", http.NoBody)
		if err != nil {
			t.Fatal(err)
		}

		originalPattern := originalRequest.Pattern

		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, originalRequest)

		if recorder.Code != http.StatusNotFound {
			t.Errorf("expected 404, got %d", recorder.Code)
		}

		// original request should not be modified
		if originalRequest.Pattern != originalPattern {
			t.Errorf("original request was modified: Pattern changed from %q to %q",
				originalPattern, originalRequest.Pattern)
		}
	})
}
