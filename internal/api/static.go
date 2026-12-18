package api

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// serveSPA serves the built frontend from distDir: an existing file is served
// as-is, anything else gets index.html so client-side routes work.
func (s *Server) serveSPA(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}

	clean := path.Clean("/" + r.URL.Path)
	if !hasDotSegment(clean) {
		if f := s.distFile(clean); f != "" {
			serveFile(w, r, f)
			return
		}
	}

	index := filepath.Join(s.distDir, "index.html")
	if !isRegularFile(index) {
		http.Error(w, "Build output not found", http.StatusNotFound)
		return
	}
	serveFile(w, r, index)
}

// distFile maps a cleaned URL path to a file under distDir, or "".
// A directory resolves to its index.html.
func (s *Server) distFile(urlPath string) string {
	p := filepath.Join(s.distDir, filepath.FromSlash(urlPath))
	info, err := os.Stat(p)
	if err != nil {
		return ""
	}
	if info.IsDir() {
		p = filepath.Join(p, "index.html")
		if !isRegularFile(p) {
			return ""
		}
	} else if !info.Mode().IsRegular() {
		return ""
	}
	return p
}

func serveFile(w http.ResponseWriter, r *http.Request, name string) {
	f, err := os.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	// ServeContent (unlike ServeFile) never redirects /index.html to /.
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

// hasDotSegment reports whether any path segment starts with "." (dotfiles
// are not served, as with express.static's default).
func hasDotSegment(p string) bool {
	for seg := range strings.SplitSeq(p, "/") {
		if strings.HasPrefix(seg, ".") {
			return true
		}
	}
	return false
}

func isRegularFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}
