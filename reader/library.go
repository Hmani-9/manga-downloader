// Package reader serves the downloaded series to a phone's browser: a list of
// series, their chapters, and each chapter's pages read straight from its
// archive. It reads CBZ and EPUB files (both ZIP archives of images) and plain
// image folders; other formats are listed but can't be opened.
package reader

import (
	"archive/zip"
	"crypto/sha1"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Series is one folder of chapters
type Series struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Chapters int       `json:"chapters"`
	Updated  time.Time `json:"updated"`
	// Cover is the ID of the chapter whose first page is the series' cover
	Cover string `json:"cover"`
	dir   string
}

// Chapter is one archive or image folder of a series
type Chapter struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Number   float64   `json:"number"`
	Readable bool      `json:"readable"`
	Added    time.Time `json:"added"`
	path     string
	folder   bool
}

// Library scans its folders for series. Each subfolder holding chapters is a
// series; chapters lying directly in a root folder are grouped under that
// folder's name.
type Library struct {
	roots []string

	mu       sync.Mutex
	series   []Series
	chapters map[string][]Chapter // by series ID
	byID     map[string]Chapter
	scanned  time.Time
}

// New returns a library over the given folders
func New(roots []string) *Library {
	return &Library{roots: roots}
}

// Roots are the folders the library scans
func (l *Library) Roots() []string { return l.roots }

var (
	imageExt = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true, ".avif": true}
	zipExt   = map[string]bool{".cbz": true, ".epub": true, ".zip": true}
	otherExt = map[string]bool{".cbr": true, ".pdf": true}
	number   = regexp.MustCompile(`\d+(?:\.\d+)?`)
)

func id(s string) string {
	h := sha1.Sum([]byte(s))
	return hex.EncodeToString(h[:8])
}

// Scan reads the folders again. It's cheap: only names and dates are read.
func (l *Library) Scan() {
	series := []Series{}
	chapters := map[string][]Chapter{}
	byID := map[string]Chapter{}

	add := func(title, dir string, chs []Chapter) {
		if len(chs) == 0 {
			return
		}
		sortChapters(chs)
		s := Series{ID: id(dir), Title: title, Chapters: len(chs), dir: dir}
		for _, c := range chs {
			if c.Added.After(s.Updated) {
				s.Updated = c.Added
			}
			byID[c.ID] = c
		}
		for _, c := range chs {
			if c.Readable {
				s.Cover = c.ID
				break
			}
		}
		series = append(series, s)
		chapters[s.ID] = chs
	}

	for _, root := range l.roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		loose := []Chapter{}
		for _, e := range entries {
			p := filepath.Join(root, e.Name())
			if c, ok := chapterOf(p, e); ok {
				loose = append(loose, c)
				continue
			}
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			add(e.Name(), p, chaptersIn(p))
		}
		add(filepath.Base(root), root+string(os.PathSeparator)+".", loose)
	}

	sort.SliceStable(series, func(i, j int) bool { return series[i].Updated.After(series[j].Updated) })

	l.mu.Lock()
	l.series, l.chapters, l.byID, l.scanned = series, chapters, byID, time.Now()
	l.mu.Unlock()
}

// chapterOf tells whether p is a chapter: an archive, or a folder of images
func chapterOf(p string, e fs.DirEntry) (Chapter, bool) {
	name := e.Name()
	if strings.HasPrefix(name, ".") {
		return Chapter{}, false
	}
	info, err := e.Info()
	if err != nil {
		return Chapter{}, false
	}
	ext := strings.ToLower(filepath.Ext(name))
	if !e.IsDir() {
		if !zipExt[ext] && !otherExt[ext] {
			return Chapter{}, false
		}
		title := strings.TrimSuffix(name, filepath.Ext(name))
		return Chapter{ID: id(p), Title: title, Number: numberOf(title), Readable: zipExt[ext], Added: info.ModTime(), path: p}, true
	}
	// a folder holding images (and no subfolders) is a raw chapter
	if pages, _ := imagesIn(p); len(pages) > 0 {
		return Chapter{ID: id(p), Title: name, Number: numberOf(name), Readable: true, Added: info.ModTime(), path: p, folder: true}, true
	}
	return Chapter{}, false
}

func chaptersIn(dir string) []Chapter {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := []Chapter{}
	for _, e := range entries {
		if c, ok := chapterOf(filepath.Join(dir, e.Name()), e); ok {
			out = append(out, c)
		}
	}
	return out
}

// numberOf is the last number of a chapter's name, which follows the series'
// own title ("One Piece 2 - 1100" is chapter 1100); -1 when it has none
func numberOf(name string) float64 {
	all := number.FindAllString(name, -1)
	if len(all) == 0 {
		return -1
	}
	// "Series - 0012 - Title 3" names chapter 12: prefer the first number after " - "
	if i := strings.Index(name, " - "); i >= 0 {
		if m := number.FindString(name[i:]); m != "" {
			n, _ := strconv.ParseFloat(m, 64)
			return n
		}
	}
	n, _ := strconv.ParseFloat(all[len(all)-1], 64)
	return n
}

func sortChapters(chs []Chapter) {
	sort.SliceStable(chs, func(i, j int) bool {
		if chs[i].Number != chs[j].Number {
			return chs[i].Number < chs[j].Number
		}
		return naturalLess(chs[i].Title, chs[j].Title)
	})
}

// naturalLess compares names with their numbers as numbers ("2" before "10")
func naturalLess(a, b string) bool {
	for a != "" && b != "" {
		na, nb := number.FindStringIndex(a), number.FindStringIndex(b)
		if na == nil || nb == nil || na[0] != nb[0] || a[:na[0]] != b[:nb[0]] {
			return a < b
		}
		x, _ := strconv.ParseFloat(a[na[0]:na[1]], 64)
		y, _ := strconv.ParseFloat(b[nb[0]:nb[1]], 64)
		if x != y {
			return x < y
		}
		a, b = a[na[1]:], b[nb[1]:]
	}
	return len(a) < len(b)
}

// List returns the series, most recently updated first
func (l *Library) List() []Series {
	l.ensure()
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Series(nil), l.series...)
}

// Chapters returns a series' chapters in reading order, and false for an unknown series
func (l *Library) Chapters(seriesID string) ([]Chapter, bool) {
	l.ensure()
	l.mu.Lock()
	defer l.mu.Unlock()
	chs, ok := l.chapters[seriesID]
	return append([]Chapter(nil), chs...), ok
}

// SeriesOf returns the series a chapter belongs to
func (l *Library) SeriesOf(chapterID string) (Series, bool) {
	l.ensure()
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, s := range l.series {
		for _, c := range l.chapters[s.ID] {
			if c.ID == chapterID {
				return s, true
			}
		}
	}
	return Series{}, false
}

// Chapter returns one chapter by ID
func (l *Library) Chapter(chapterID string) (Chapter, bool) {
	l.ensure()
	l.mu.Lock()
	defer l.mu.Unlock()
	c, ok := l.byID[chapterID]
	return c, ok
}

// ensure scans when the last scan is older than a few seconds, so new
// downloads show up without a restart
func (l *Library) ensure() {
	l.mu.Lock()
	stale := time.Since(l.scanned) > 10*time.Second
	l.mu.Unlock()
	if stale {
		l.Scan()
	}
}

// imagesIn lists a folder's images in page order
func imagesIn(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, e := range entries {
		if e.IsDir() {
			return nil, nil
		}
		if imageExt[strings.ToLower(filepath.Ext(e.Name()))] {
			out = append(out, e.Name())
		}
	}
	sort.Slice(out, func(i, j int) bool { return naturalLess(out[i], out[j]) })
	return out, nil
}

// zipImages lists an archive's images in page order (an EPUB's images are its
// pages, the first one doubling as the cover)
func zipImages(r *zip.Reader) []*zip.File {
	out := []*zip.File{}
	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if imageExt[strings.ToLower(filepath.Ext(f.Name))] {
			out = append(out, f)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return naturalLess(out[i].Name, out[j].Name) })
	return out
}
