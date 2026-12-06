package reader

import (
	"archive/zip"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNumberOf(t *testing.T) {
	cases := map[string]float64{
		"One Piece - 0012":          12,
		"One Piece 2 - 1100":        1100,
		"Series - 0010.5 - Title 3": 10.5,
		"Chapter 7":                 7,
		"no number":                 -1,
	}
	for in, want := range cases {
		if got := numberOf(in); got != want {
			t.Errorf("numberOf(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestNaturalLess(t *testing.T) {
	if !naturalLess("2.png", "10.png") || naturalLess("10.png", "2.png") {
		t.Error("numbers must compare as numbers")
	}
	if !naturalLess("ch 1/003.jpg", "ch 2/001.jpg") {
		t.Error("folders must come first")
	}
}

func writeCBZ(t *testing.T, path string, pages ...string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for _, p := range pages {
		w, _ := z.Create(p)
		_, _ = w.Write([]byte(p))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
}

func TestServer(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "Series")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeCBZ(t, filepath.Join(dir, "Series - 0010.cbz"), "10.jpg", "2.jpg", "1.jpg", "ComicInfo.xml")
	writeCBZ(t, filepath.Join(dir, "Series - 0002.cbz"), "1.jpg")

	lib := New([]string{root})
	h := (&Server{Library: lib, Pin: "42"}).Handler()

	get := func(path string, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	if w := get("/api/series", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("without the pin: %d", w.Code)
	}
	pin := &http.Cookie{Name: pinCookie, Value: "42"}

	var list struct{ Series []Series }
	_ = json.Unmarshal(get("/api/series", pin).Body.Bytes(), &list)
	if len(list.Series) != 1 || list.Series[0].Chapters != 2 {
		t.Fatalf("series: %+v", list.Series)
	}
	chs, _ := lib.Chapters(list.Series[0].ID)
	if chs[0].Number != 2 || chs[1].Number != 10 {
		t.Fatalf("chapter order: %+v", chs)
	}
	if list.Series[0].Cover != chs[0].ID {
		t.Errorf("cover should be the first chapter")
	}

	var ch struct {
		Pages      int
		Prev, Next string
	}
	_ = json.Unmarshal(get("/api/chapters/"+chs[1].ID, pin).Body.Bytes(), &ch)
	if ch.Pages != 3 || ch.Prev != chs[0].ID || ch.Next != "" {
		t.Fatalf("chapter: %+v", ch)
	}
	for n, want := range []string{"1.jpg", "2.jpg", "10.jpg"} {
		w := get("/api/chapters/"+chs[1].ID+"/pages/"+string(rune('0'+n)), pin)
		if w.Body.String() != want || w.Header().Get("Content-Type") != "image/jpeg" {
			t.Errorf("page %d: %q %q", n, w.Body.String(), w.Header().Get("Content-Type"))
		}
	}
	if w := get("/api/chapters/"+chs[1].ID+"/pages/3", pin); w.Code != http.StatusNotFound {
		t.Errorf("a page past the end: %d", w.Code)
	}
	if w := get("/", nil); w.Code != http.StatusOK {
		t.Errorf("the app itself must load without the pin: %d", w.Code)
	}
}

func TestEmptyLibraryListsNoSeries(t *testing.T) {
	w := httptest.NewRecorder()
	(&Server{Library: New([]string{t.TempDir()})}).Handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/series", nil))
	if !strings.Contains(w.Body.String(), `"series":[]`) {
		t.Fatalf("an empty library must list an empty array, the app reads its length: %s", w.Body.String())
	}
}
