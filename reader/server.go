package reader

import (
	"archive/zip"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

//go:embed web
var web embed.FS

// Server is the reader's HTTP handler
type Server struct {
	Library *Library
	// Updater is nil when updates are off
	Updater *Updater
	// Pin, when set, has to be typed once on each device before anything is shown
	Pin string
}

const pinCookie = "md-reader-pin"

// Handler returns the routes
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(web, "web")
	mux.Handle("GET /", http.FileServerFS(static))

	mux.HandleFunc("POST /api/login", s.login)
	mux.HandleFunc("GET /api/series", s.guard(s.series))
	mux.HandleFunc("GET /api/series/{id}", s.guard(s.seriesChapters))
	mux.HandleFunc("GET /api/chapters/{id}", s.guard(s.chapter))
	mux.HandleFunc("GET /api/chapters/{id}/pages/{n}", s.guard(s.page))
	mux.HandleFunc("GET /api/status", s.guard(s.status))
	mux.HandleFunc("POST /api/update", s.guard(s.update))

	return mux
}

func (s *Server) authorized(r *http.Request) bool {
	if s.Pin == "" {
		return true
	}
	c, err := r.Cookie(pinCookie)
	return err == nil && subtle.ConstantTimeCompare([]byte(c.Value), []byte(s.Pin)) == 1
}

func (s *Server) guard(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.authorized(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "pin"})
			return
		}
		h(w, r)
	}
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var body struct{ Pin string }
	_ = json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&body)
	if s.Pin != "" && subtle.ConstantTimeCompare([]byte(body.Pin), []byte(s.Pin)) != 1 {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "pin"})
		return
	}
	http.SetCookie(w, &http.Cookie{Name: pinCookie, Value: body.Pin, Path: "/", MaxAge: 365 * 24 * 3600, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) series(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"series": s.Library.List(), "roots": s.Library.Roots()})
}

func (s *Server) seriesChapters(w http.ResponseWriter, r *http.Request) {
	chs, ok := s.Library.Chapters(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	var title string
	for _, se := range s.Library.List() {
		if se.ID == r.PathValue("id") {
			title = se.Title
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": r.PathValue("id"), "title": title, "chapters": chs})
}

// chapter returns a chapter with its page count and its neighbours
func (s *Server) chapter(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	c, ok := s.Library.Chapter(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	se, _ := s.Library.SeriesOf(id)
	chs, _ := s.Library.Chapters(se.ID)
	var prev, next string
	for i, x := range chs {
		if x.ID != id {
			continue
		}
		if i > 0 {
			prev = chs[i-1].ID
		}
		if i+1 < len(chs) {
			next = chs[i+1].ID
		}
	}
	pages, err := pageNames(c)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"chapter": c, "series": se.ID, "seriesTitle": se.Title,
		"pages": len(pages), "prev": prev, "next": next,
	})
}

type unreadable struct{}

func (unreadable) Error() string {
	return "this format can't be read here: use CBZ, EPUB or raw output"
}

// pageNames lists a chapter's pages, by entry or file name
func pageNames(c Chapter) ([]string, error) {
	if !c.Readable {
		return nil, unreadable{}
	}
	if c.folder {
		return imagesIn(c.path)
	}
	z, err := zip.OpenReader(c.path)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	out := []string{}
	for _, f := range zipImages(&z.Reader) {
		out = append(out, f.Name)
	}
	return out, nil
}

// page streams one page, numbered from 0
func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	c, ok := s.Library.Chapter(r.PathValue("id"))
	n, err := strconv.Atoi(r.PathValue("n"))
	if !ok || err != nil || n < 0 || !c.Readable {
		http.NotFound(w, r)
		return
	}
	// pages never change under a chapter's ID unless the file is replaced, which a reload shows
	w.Header().Set("Cache-Control", "private, max-age=86400")

	if c.folder {
		names, err := imagesIn(c.path)
		if err != nil || n >= len(names) {
			http.NotFound(w, r)
			return
		}
		f, err := os.Open(filepath.Join(c.path, names[n]))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		serveImage(w, names[n], f)
		return
	}

	z, err := zip.OpenReader(c.path)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer z.Close()
	imgs := zipImages(&z.Reader)
	if n >= len(imgs) {
		http.NotFound(w, r)
		return
	}
	rc, err := imgs[n].Open()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rc.Close()
	serveImage(w, imgs[n].Name, rc)
}

func serveImage(w http.ResponseWriter, name string, r io.Reader) {
	ext := strings.ToLower(filepath.Ext(name))
	t := mime.TypeByExtension(ext)
	switch ext {
	case ".avif":
		t = "image/avif"
	case ".webp":
		t = "image/webp"
	}
	if t != "" {
		w.Header().Set("Content-Type", t)
	}
	_, _ = io.Copy(w, r)
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Updater.Status())
}

func (s *Server) update(w http.ResponseWriter, r *http.Request) {
	if s.Updater == nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "updates are off"})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"started": s.Updater.Now()})
}
