package api

import (
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"

	"github.com/anxhukumar/reattempt-ai/web"
)

func (s *Server) staticHandler() http.Handler {
	var root fs.FS
	localDir := strings.TrimSpace(os.Getenv("WEB_DIR"))
	isLocal := localDir != ""

	if isLocal {
		root = os.DirFS(localDir)
		s.Logger.Info("serving frontend from local directory", "web_dir", localDir)
	} else {
		root = web.Assets
		s.Logger.Info("serving frontend from embedded assets")
	}

	fileServer := http.FileServer(http.FS(root))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Never fall back to index.html for mistyped API or webhook routes.
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/webhooks/") {
			RespondWithWarn(w, s.Logger, "route not found", "not found", nil, http.StatusNotFound)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		setFrontendSecurityHeaders(w)

		cleanPath := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if cleanPath == "" {
			cleanPath = "index.html"
		}

		// Block hidden dotfiles and source files from ever being served.
		if strings.HasPrefix(cleanPath, ".") || strings.HasSuffix(cleanPath, ".go") {
			http.NotFound(w, r)
			return
		}

		info, err := fs.Stat(root, cleanPath)
		if err != nil || info.IsDir() {
			// Unknown non-API routes serve index.html; missing static assets return 404.
			if strings.Contains(path.Base(cleanPath), ".") {
				http.NotFound(w, r)
				return
			}
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/"
			if isLocal {
				w.Header().Set("Cache-Control", "no-store")
			} else {
				w.Header().Set("Cache-Control", "no-cache")
			}
			fileServer.ServeHTTP(w, r2)
			return
		}

		if isLocal {
			w.Header().Set("Cache-Control", "no-store")
		} else if cleanPath == "index.html" {
			w.Header().Set("Cache-Control", "no-cache")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=3600")
		}

		fileServer.ServeHTTP(w, r)
	})
}

func setFrontendSecurityHeaders(w http.ResponseWriter) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set(
		"Content-Security-Policy",
		"default-src 'self'; script-src 'self'; style-src 'self' https://fonts.googleapis.com; font-src 'self' https://fonts.gstatic.com; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'",
	)
}
