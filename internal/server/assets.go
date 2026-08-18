package server

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"strings"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static/*
var staticFS embed.FS

type Assets struct {
	fsys   fs.FS
	names  map[string]string
	lookup map[string]string
	dev    bool
}

func NewAssets(dev bool) (*Assets, error) {
	if dev {
		return &Assets{fsys: os.DirFS("internal/server/static"), dev: true}, nil
	}

	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		return nil, err
	}
	names, lookup, err := computeFingerprints(sub)
	if err != nil {
		return nil, err
	}
	return &Assets{fsys: sub, names: names, lookup: lookup}, nil
}

func (a *Assets) Path(name string) string {
	names := a.names
	if a.dev {
		var err error
		names, _, err = computeFingerprints(a.fsys)
		if err != nil {
			return "/assets/" + name
		}
	}
	return "/assets/" + names[name]
}

func (a *Assets) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested := strings.TrimPrefix(r.URL.Path, "/assets/")

		lookup := a.lookup
		if a.dev {
			var err error
			_, lookup, err = computeFingerprints(a.fsys)
			if err != nil {
				http.Error(w, "asset error", http.StatusInternalServerError)
				return
			}
		}

		realName, ok := lookup[requested]
		if !ok {
			http.NotFound(w, r)
			return
		}
		data, err := fs.ReadFile(a.fsys, realName)
		if err != nil {
			http.NotFound(w, r)
			return
		}

		if ct := mime.TypeByExtension(path.Ext(realName)); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		if a.dev {
			w.Header().Set("Cache-Control", "no-store")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		w.Write(data)
	})
}

func computeFingerprints(fsys fs.FS) (map[string]string, map[string]string, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, nil, err
	}

	names := make(map[string]string, len(entries))
	lookup := make(map[string]string, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		data, err := fs.ReadFile(fsys, e.Name())
		if err != nil {
			return nil, nil, err
		}
		sum := sha256.Sum256(data)
		hash := hex.EncodeToString(sum[:])[:8]
		fingerprinted := fingerprintName(e.Name(), hash)
		names[e.Name()] = fingerprinted
		lookup[fingerprinted] = e.Name()
	}
	return names, lookup, nil
}

func fingerprintName(name, hash string) string {
	ext := path.Ext(name)
	base := strings.TrimSuffix(name, ext)
	return fmt.Sprintf("%s.%s%s", base, hash, ext)
}
