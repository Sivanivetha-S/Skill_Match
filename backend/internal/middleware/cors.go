package middleware

import (
	"net/http"
	"strings"

	"skillmatch/internal/handlers"
)

// CORS lets the React app (a different origin in development) call this API.
//
// How it works, simply: the browser adds an Origin header to cross-site requests.
// If that origin is in our allowed list, we answer with Access-Control-Allow-Origin
// and the browser lets the page read the response. Before "non-simple" requests
// (JSON bodies, Authorization header) the browser first sends an OPTIONS
// "preflight" request asking what is allowed; we answer that here.
//
// Design choices:
//   - Exact origin matching only. There is no "*" wildcard.
//   - No cookies are used (we use Bearer tokens), so Allow-Credentials is not set.
//   - Requests from other origins are still served but get no CORS headers, because
//     a deployed site behind a reverse proxy sends its own Origin on same-site POSTs.
//     CORS controls what browsers let pages read; it is not server-side access control.
func CORS(allowedOrigins []string) func(http.Handler) http.Handler {
	allowed := make(map[string]struct{}, len(allowedOrigins))
	for _, o := range allowedOrigins {
		if o = strings.TrimSpace(o); o != "" {
			allowed[o] = struct{}{}
		}
	}

	const (
		allowMethods = "GET, POST, PUT, PATCH, DELETE, OPTIONS"
		allowHeaders = "Authorization, Content-Type, X-Guest-Token"
		exposeHeader = "Content-Disposition" // lets the frontend read the PDF filename
		maxAge       = "600"                 // browsers may cache the preflight for 10 minutes
	)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Responses differ by Origin, so caches must not mix them up.
			w.Header().Add("Vary", "Origin")

			origin := r.Header.Get("Origin")
			if origin == "" {
				next.ServeHTTP(w, r) // not a browser cross-origin request
				return
			}

			_, originAllowed := allowed[origin]
			preflight := r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != ""

			if !originAllowed {
				if preflight {
					handlers.WriteError(w, http.StatusForbidden, handlers.CodeForbidden,
						"This origin is not allowed.")
					return
				}
				next.ServeHTTP(w, r)
				return
			}

			w.Header().Set("Access-Control-Allow-Origin", origin)

			if preflight {
				w.Header().Add("Vary", "Access-Control-Request-Method")
				w.Header().Add("Vary", "Access-Control-Request-Headers")
				w.Header().Set("Access-Control-Allow-Methods", allowMethods)
				w.Header().Set("Access-Control-Allow-Headers", allowHeaders)
				w.Header().Set("Access-Control-Max-Age", maxAge)
				w.WriteHeader(http.StatusNoContent)
				return
			}

			w.Header().Set("Access-Control-Expose-Headers", exposeHeader)
			next.ServeHTTP(w, r)
		})
	}
}
