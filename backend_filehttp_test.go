package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func getLocal(t *testing.T, h http.Handler, p string) (int, string) {
	t.Helper()
	req := httptest.NewRequest("GET", "/__file?src=local&p="+url.QueryEscape(p), nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body, _ := io.ReadAll(rec.Result().Body)
	return rec.Code, string(body)
}

func TestFileHandlerServesOnlyListedFiles(t *testing.T) {
	listed := t.TempDir()
	secret := t.TempDir()
	if err := os.WriteFile(filepath.Join(listed, "pic.txt"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(listed, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(secret, "id_rsa"), []byte("SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}

	a := &App{}
	h := a.fileHandler()

	// Not listed yet: refused.
	if code, _ := getLocal(t, h, filepath.Join(listed, "pic.txt")); code != http.StatusForbidden {
		t.Fatalf("unlisted file: want 403, got %d", code)
	}

	if _, err := a.ListLocalFiles(listed); err != nil {
		t.Fatal(err)
	}

	// Listed file: served (also via the frontend's "dir/" + name form).
	if code, body := getLocal(t, h, listed+"/pic.txt"); code != http.StatusOK || body != "hello" {
		t.Fatalf("listed file: want 200 hello, got %d %q", code, body)
	}

	// File in a folder that was never listed: refused.
	if code, body := getLocal(t, h, filepath.Join(secret, "id_rsa")); code != http.StatusForbidden || body == "SECRET" {
		t.Fatalf("other dir: want 403, got %d %q", code, body)
	}

	// Traversal out of the listed folder: refused.
	trav := listed + "/../" + filepath.Base(secret) + "/id_rsa"
	if code, body := getLocal(t, h, trav); code != http.StatusForbidden || body == "SECRET" {
		t.Fatalf("traversal: want 403, got %d %q", code, body)
	}

	// A listed directory is not a file.
	if code, _ := getLocal(t, h, filepath.Join(listed, "sub")); code != http.StatusForbidden {
		t.Fatalf("directory: want 403, got %d", code)
	}
}

func TestGrantLocalDirKeepsRecentDirsOnly(t *testing.T) {
	var first string
	for i := 0; i < maxGrantedDirs+2; i++ {
		d := t.TempDir()
		if err := os.WriteFile(filepath.Join(d, "f"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		entries, _ := os.ReadDir(d)
		grantLocalDir(d, entries)
		if i == 0 {
			first = d
		}
	}
	if _, ok := grantedLocalFile(filepath.Join(first, "f")); ok {
		t.Fatal("oldest listed folder should have been dropped")
	}
	localGrantMu.Lock()
	n := len(localGrants)
	localGrantMu.Unlock()
	if n > maxGrantedDirs {
		t.Fatalf("grant table grew to %d dirs", n)
	}
}
