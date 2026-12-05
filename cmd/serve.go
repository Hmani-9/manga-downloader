package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/elboletaire/manga-downloader/library"
	"github.com/elboletaire/manga-downloader/reader"
	"github.com/fatih/color"
	"github.com/spf13/cobra"
)

var serveOpts struct {
	addr  string
	dirs  []string
	every time.Duration
	pin   string
}

// serveCmd serves the library's downloads to a phone's browser, updating it now and then
var serveCmd = &cobra.Command{
	Use:   "serve [flags] [file]",
	Short: "Serves the library's chapters to read on a phone, and keeps it up to date",
	Long: fmt.Sprintf(`Serves the downloaded chapters as a reader web app, so a phone or tablet on the same network can read them in its browser (and add it to its home screen). The chapters are read from the folders the series.yaml downloads to, or from the --dir folders. CBZ, EPUB and raw image folders can be read.

Every --update-every, and when the reader's "update now" is pressed, the library is updated as "manga-downloader library" does, so new chapters show up on their own.

The file is the argument, or %s by default.`, libraryDefaultPath()),
	Example: colorizeHelp(`  manga-downloader serve

Would serve the series of the config folder's series.yaml on port 8080, updating them every 6 hours.

  manga-downloader serve --dir ~/Manga --update-every 0 --pin 1234

Would serve ~/Manga without updating it, asking each device for the PIN 1234 once.`),
	Args: cobra.MaximumNArgs(1),
	Run:  runServe,
}

func runServe(cmd *cobra.Command, args []string) {
	path := libraryFile(args)
	roots := serveOpts.dirs
	hasFile := true

	f, err := library.Load(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		hasFile = false
		if len(roots) == 0 {
			red("%s", missingLibraryMessage(path))
			red("or name the folders to read with --dir")
			exit(1)
		}
		yellow("%s doesn't exist: serving the --dir folders without updates", path)
	case err != nil:
		cerr(err, "")
	case len(roots) == 0:
		roots = libraryRoots(f)
	}

	for i, r := range roots {
		if abs, err := filepath.Abs(r); err == nil {
			roots[i] = abs
		}
	}

	lib := reader.New(roots)
	lib.Scan()
	srv := &reader.Server{Library: lib, Pin: serveOpts.pin}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if hasFile {
		self, err := os.Executable()
		cerr(err, "")
		u := &reader.Updater{Every: serveOpts.every, Run: func(ctx context.Context) (string, error) {
			return runLibraryProcess(ctx, self, path)
		}}
		u.Start(ctx)
		srv.Updater = u
	}

	ln, err := net.Listen("tcp", serveOpts.addr)
	cerr(err, "")
	port := ln.Addr().(*net.TCPAddr).Port

	color.Green("Reading from:")
	for _, r := range roots {
		fmt.Println("  " + r)
	}
	color.Green("Open one of these on your phone (same Wi-Fi), then Share → Add to Home Screen:")
	for _, u := range serveURLs(ln.Addr().(*net.TCPAddr).IP, port) {
		fmt.Println("  " + u)
	}
	if hasFile && serveOpts.every > 0 {
		fmt.Printf("The library updates now and every %s. Ctrl+C stops the server.\n", serveOpts.every)
	}

	hs := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = hs.Shutdown(shut)
	}()
	if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		cerr(err, "")
	}
}

// libraryRoots are the output folders the file's series download to
func libraryRoots(f *library.File) []string {
	seen := map[string]bool{}
	out := []string{}
	add := func(dir string) {
		if dir == "" {
			dir = "."
		}
		if !seen[dir] {
			seen[dir] = true
			out = append(out, dir)
		}
	}
	if s, err := f.DefaultSettings(); err == nil {
		add(s.OutputDir)
	}
	if resolved, err := resolveLibrary(f, nil); err == nil {
		for _, r := range resolved {
			if r.Err == nil {
				add(r.Settings.OutputDir)
			}
		}
	}
	return out
}

// runLibraryProcess runs "library" in a child process, so a run that crashes
// or hangs on a site never takes the server down; it returns the output's tail
func runLibraryProcess(ctx context.Context, self, path string) (string, error) {
	c := exec.CommandContext(ctx, self, "library", path)
	c.Env = append(os.Environ(), "NO_COLOR=1")
	var out bytes.Buffer
	c.Stdout, c.Stderr = &out, &out
	err := c.Run()
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) > 30 {
		lines = lines[len(lines)-30:]
	}
	tail := strings.Join(lines, "\n")
	if err != nil {
		yellow("library update ended with an error: %v", err)
	} else {
		color.Green("library updated")
	}
	return tail, err
}

// serveURLs are the addresses a phone on the network can reach
func serveURLs(bound net.IP, port int) []string {
	if !bound.IsUnspecified() {
		return []string{fmt.Sprintf("http://%s", net.JoinHostPort(bound.String(), fmt.Sprint(port)))}
	}
	out := []string{}
	if host, err := os.Hostname(); err == nil && host != "" {
		host = strings.TrimSuffix(host, ".local")
		out = append(out, fmt.Sprintf("http://%s.local:%d", host, port))
	}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		ipn, ok := a.(*net.IPNet)
		if !ok || ipn.IP.IsLoopback() || ipn.IP.To4() == nil || ipn.IP.IsLinkLocalUnicast() {
			continue
		}
		out = append(out, fmt.Sprintf("http://%s:%d", ipn.IP, port))
	}
	if len(out) == 0 {
		out = append(out, fmt.Sprintf("http://localhost:%d", port))
	}
	return out
}

func init() {
	fs := serveCmd.Flags()
	fs.StringVar(&serveOpts.addr, "addr", ":8080", "address to listen on")
	fs.StringSliceVar(&serveOpts.dirs, "dir", nil, "folder to read the series from, instead of the series.yaml's output folders (repeatable)")
	fs.DurationVar(&serveOpts.every, "update-every", 6*time.Hour, "how often to update the library (0 updates only when asked)")
	fs.StringVar(&serveOpts.pin, "pin", "", "a PIN each device types once before reading")
	rootCmd.AddCommand(serveCmd)
}
