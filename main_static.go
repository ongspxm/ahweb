package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

func newStaticHandler(assetsFS fs.FS) (http.Handler, error) {
	subFS, err := fs.Sub(assetsFS, "web")
	if err != nil {
		return nil, err
	}
	etags, err := computeStaticETags(subFS)
	if err != nil {
		return nil, err
	}
	fileServer := http.FileServer(http.FS(subFS))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			fileServer.ServeHTTP(w, r)
			return
		}
		compressible := isCompressibleAsset(r.URL.Path)
		shouldGzip := compressible && r.Method == http.MethodGet && r.Header.Get("Range") == "" && acceptsGzip(r.Header.Get("Accept-Encoding"))
		assetPath := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if assetPath == "" || strings.HasSuffix(r.URL.Path, "/") {
			assetPath = path.Join(assetPath, "index.html")
		}
		etag := etags[assetPath].identity
		if shouldGzip {
			etag = etags[assetPath].gzip
		}
		sw := &staticResponseWriter{
			ResponseWriter: w,
			etag:           etag,
			cacheControl:   staticCacheControl(r.URL.Path),
			varyAcceptEnc:  compressible,
			matchETag:      etag != "" && etagMatches(r.Header.Get("If-None-Match"), etag),
			shouldGzip:     shouldGzip,
		}
		defer sw.close()
		fileServer.ServeHTTP(sw, r)
	}), nil
}

type staticETag struct {
	identity string
	gzip     string
}

func computeStaticETags(subFS fs.FS) (map[string]staticETag, error) {
	etags := make(map[string]staticETag)
	err := fs.WalkDir(subFS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, err := fs.ReadFile(subFS, p)
		if err != nil {
			return err
		}
		identity, gzipTag := fmt.Sprintf(`"%x"`, sha256.Sum256(data)), ""
		if isCompressibleAsset(p) {
			var compressed bytes.Buffer
			gz := gzip.NewWriter(&compressed)
			if _, err := gz.Write(data); err != nil {
				return err
			}
			if err := gz.Close(); err != nil {
				return err
			}
			gzipTag = fmt.Sprintf(`"%x"`, sha256.Sum256(compressed.Bytes()))
		}
		etags[p] = staticETag{identity, gzipTag}
		return nil
	})
	return etags, err
}

func staticCacheControl(urlPath string) string {
	if urlPath == "/lib" || strings.HasPrefix(urlPath, "/lib/") {
		return "public, max-age=86400"
	}
	return "no-cache"
}

func isCompressibleAsset(urlPath string) bool {
	if urlPath == "/" || strings.HasSuffix(urlPath, "/") {
		return true
	}
	switch strings.ToLower(path.Ext(urlPath)) {
	case ".html", ".js", ".css", ".svg":
		return true
	default:
		return false
	}
}

func acceptsGzip(header string) bool {
	for _, item := range strings.Split(header, ",") {
		parts := strings.Split(strings.TrimSpace(item), ";")
		if !strings.EqualFold(strings.TrimSpace(parts[0]), "gzip") {
			continue
		}
		zeroQ := false
		for _, param := range parts[1:] {
			kv := strings.SplitN(strings.TrimSpace(param), "=", 2)
			if len(kv) == 2 && strings.EqualFold(strings.TrimSpace(kv[0]), "q") {
				q := strings.TrimSpace(kv[1])
				if q == "0" || q == "0.0" || q == "0.00" || q == "0.000" {
					zeroQ = true
				}
			}
		}
		if !zeroQ {
			return true
		}
	}
	return false
}

func etagMatches(header, etag string) bool {
	if header == "" {
		return false
	}
	for _, part := range strings.Split(header, ",") {
		tag := strings.TrimSpace(part)
		if tag == "*" || strings.TrimPrefix(tag, "W/") == etag {
			return true
		}
	}
	return false
}

type staticResponseWriter struct {
	http.ResponseWriter
	etag          string
	cacheControl  string
	varyAcceptEnc bool
	matchETag     bool
	shouldGzip    bool
	wroteHeader   bool
	suppressBody  bool
	gz            *gzip.Writer
}

func (sw *staticResponseWriter) WriteHeader(status int) {
	if sw.wroteHeader {
		return
	}
	sw.wroteHeader = true
	h := sw.Header()
	if status == http.StatusOK || status == http.StatusPartialContent || status == http.StatusNotModified || status == http.StatusMovedPermanently {
		h.Set("Cache-Control", sw.cacheControl)
	}
	if sw.etag != "" && (status == http.StatusOK || status == http.StatusPartialContent || status == http.StatusNotModified) {
		h.Set("ETag", sw.etag)
		if sw.varyAcceptEnc {
			h.Set("Vary", "Accept-Encoding")
		}
	}
	if sw.matchETag && (status == http.StatusOK || status == http.StatusPartialContent) {
		h.Del("Content-Length")
		h.Del("Content-Range")
		h.Del("Content-Type")
		h.Del("Content-Encoding")
		h.Del("Accept-Ranges")
		sw.suppressBody = true
		sw.ResponseWriter.WriteHeader(http.StatusNotModified)
		return
	}
	if status == http.StatusOK {
		if sw.shouldGzip {
			h.Del("Content-Length")
			h.Set("Content-Encoding", "gzip")
			sw.gz = gzip.NewWriter(sw.ResponseWriter)
		}
	}
	sw.ResponseWriter.WriteHeader(status)
}

func (sw *staticResponseWriter) Write(p []byte) (int, error) {
	if !sw.wroteHeader {
		sw.WriteHeader(http.StatusOK)
	}
	if sw.suppressBody {
		return len(p), nil
	}
	if sw.gz != nil {
		return sw.gz.Write(p)
	}
	return sw.ResponseWriter.Write(p)
}

func (sw *staticResponseWriter) close() {
	if sw.gz != nil {
		_ = sw.gz.Close()
	}
}
