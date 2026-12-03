package main

import (
	"os"
	"path/filepath"
	"sync"
)

// Local-file grants for the /__file route (backend_filehttp.go).
//
// The Files view's image and text viewers only ever open files from a folder
// the backend itself just listed (ListLocalFiles). So rather than serving any
// path a request names, ListLocalFiles records the non-directory entries it
// returned, and /__file serves a local file only if it is one of those. The
// path handed to the filesystem is the one recorded here, never the request's.
//
// Anything that gets a request into the webview (a malicious page, injected
// markup) therefore can't read arbitrary files like ~/.ssh/id_rsa - only files
// in folders the user has browsed to. Only the most recent folders are kept.

const maxGrantedDirs = 16

var (
	localGrantMu    sync.Mutex
	localGrantOrder []string                         // listed dirs, oldest first
	localGrants     = map[string]map[string]string{} // dir -> clean file path -> same path
)

// grantLocalDir records the files (and symlinks) listed in dir.
func grantLocalDir(dir string, entries []os.DirEntry) {
	dir = filepath.Clean(dir)
	files := make(map[string]string, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		full := filepath.Join(dir, e.Name())
		files[full] = full
	}

	localGrantMu.Lock()
	defer localGrantMu.Unlock()
	if _, seen := localGrants[dir]; seen {
		for i, d := range localGrantOrder { // move to most-recent
			if d == dir {
				localGrantOrder = append(localGrantOrder[:i], localGrantOrder[i+1:]...)
				break
			}
		}
	}
	localGrants[dir] = files
	localGrantOrder = append(localGrantOrder, dir)
	for len(localGrantOrder) > maxGrantedDirs {
		delete(localGrants, localGrantOrder[0])
		localGrantOrder = localGrantOrder[1:]
	}
}

// grantedLocalFile returns the recorded path for a requested one, if the Files
// view listed it. The returned string comes from the grant table, not from p.
func grantedLocalFile(p string) (string, bool) {
	clean := filepath.Clean(p)
	dir := filepath.Dir(clean)

	localGrantMu.Lock()
	defer localGrantMu.Unlock()
	files, ok := localGrants[dir]
	if !ok {
		return "", false
	}
	path, ok := files[clean]
	return path, ok
}
