package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/ryanzhangtianran/Connaio/internal/core"
)

func TestNewerVersion(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"1.0.1", "1.0.0", true}, {"1.0.10", "1.0.9", true}, {"1.0.0", "1.0.0", false}, {"1.0", "1.0.1", false}, {"2", "1.9.9", true},
		{"1.0.0", "1.0.0-rc.1", true}, {"1.0.0-rc.1", "1.0.0", false}, {"1.0.0-rc.10", "1.0.0-rc.9", true}, {"1.0.0-rc.1", "0.1.38", true}, {"1.0.0-rc.1", "1.0.0-rc.1", false}} {
		if got := newerVersion(c.a, c.b); got != c.want {
			t.Errorf("newerVersion(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestFetchToChecksTheDigest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("package")) }))
	defer srv.Close()
	sum := sha256.Sum256([]byte("package"))
	path := filepath.Join(t.TempDir(), "p")
	if err := fetchTo(srv.Client(), srv.URL, path, hex.EncodeToString(sum[:]), nil); err != nil {
		t.Fatal(err)
	}
	if err := fetchTo(srv.Client(), srv.URL, path, "00", nil); err == nil {
		t.Fatal("a package whose digest doesn't match must be refused")
	}
}

func TestInstallUpdateSingleFlight(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var downloads atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			json.NewEncoder(w).Encode(releaseInfo(srv.URL + "/pkg"))
		case "/pkg":
			n := downloads.Add(1)
			w.Header().Set("Content-Length", "10")
			w.Write([]byte("12345"))
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			if n == 1 {
				close(started)
				<-release
			}
			w.Write([]byte("67890"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	prevAPI, prevVer := releaseAPI, appVersion
	releaseAPI, appVersion = srv.URL+"/latest", "1.0.0"
	defer func() { releaseAPI, appVersion = prevAPI, prevVer }()

	s := &SettingsService{core: &CoreService{core: core.New(t.TempDir())}}
	firstErr := make(chan error, 1)
	go func() { firstErr <- s.InstallUpdate() }()

	<-started
	if st := s.UpdateStatus(); st.Stage == "" {
		t.Fatalf("expected active update status while downloading, got %+v", st)
	}
	if err := s.InstallUpdate(); err == nil {
		t.Fatal("concurrent InstallUpdate must be refused")
	}
	if got := downloads.Load(); got != 1 {
		t.Fatalf("expected 1 download, got %d", got)
	}

	close(release)
	if err := <-firstErr; err == nil {
		t.Fatal("expected digest mismatch error from dummy package")
	}
	if st := s.UpdateStatus(); st.Stage != "" {
		t.Fatalf("expected idle update status after failure, got %+v", st)
	}
	// After failure, a retry is allowed to run.
	if err := s.InstallUpdate(); err == nil {
		t.Fatal("expected digest mismatch error on retry")
	}
	if got := downloads.Load(); got != 2 {
		t.Fatalf("expected retry to start a new download, got %d", got)
	}
}

func releaseInfo(pkgURL string) release {
	return release{
		Tag:    "v99.0.0",
		Assets: []asset{{Name: "connaio" + updateAsset, URL: pkgURL, Digest: "sha256:00"}},
	}
}
