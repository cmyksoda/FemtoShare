package handlers

import (
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gorilla/mux"

	"github.com/cmyksoda/femtoshare/femtoshare"
	"github.com/cmyksoda/femtoshare/store"
)

// maxEntryUnlockRequestBytes bounds the body of a request to unlock an entry.
// Even a passphrase of MaxPassphraseLength code points that form encoding
// percent-escapes entirely into 4-byte sequences fits well within it.
const maxEntryUnlockRequestBytes = 4096

// maxCharsetSampleBytes is how much of a text entry is read to decide whether
// it is UTF-8.
const maxCharsetSampleBytes = 256 * 1024

type entryUnlockRequest struct {
	EntryID    femtoshare.EntryID
	Passphrase femtoshare.DownloadPassphrase
}

func (s Server) entryGet() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := femtoshare.EntryIDFromString(mux.Vars(r)["id"])
		if err != nil {
			log.Printf("error parsing ID: %v", err)
			http.Error(w, fmt.Sprintf("bad entry ID: %v", err), http.StatusBadRequest)
			return
		}

		entry, err := s.store.GetEntryMetadata(id)
		if _, ok := errors.AsType[store.EntryNotFoundError](err); ok {
			http.Error(w, "entry not found", http.StatusNotFound)
			return
		} else if err != nil {
			log.Printf("error retrieving entry with id %v: %v", id, err)
			http.Error(w, "failed to retrieve entry", http.StatusInternalServerError)
			return
		}
		if !entry.DownloadPassphrase.Empty() {
			// Prevent caches from serving a password-bypassing download after an
			// administrator downloads this entry with their session cookie.
			w.Header().Set("Cache-Control", "no-store")
			if !isAuthenticated(r.Context()) {
				http.Redirect(w, r, entryUnlockPath(entry.ID), http.StatusFound)
				return
			}
		}
		s.serveEntryContent(w, r, entry)
	}
}

func (s Server) entryUnlockGet() http.HandlerFunc {
	t := parseTemplates("templates/pages/entry-unlock.html")
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := femtoshare.EntryIDFromString(mux.Vars(r)["id"])
		if err != nil {
			log.Printf("error parsing ID: %v", err)
			http.Error(w, fmt.Sprintf("bad entry ID: %v", err), http.StatusBadRequest)
			return
		}

		entry, err := s.store.GetEntryMetadata(id)
		if _, ok := errors.AsType[store.EntryNotFoundError](err); ok {
			http.Error(w, "entry not found", http.StatusNotFound)
			return
		} else if err != nil {
			log.Printf("error retrieving entry with id %v: %v", id, err)
			http.Error(w, "failed to retrieve entry", http.StatusInternalServerError)
			return
		}

		// Prevent caches from serving a password-bypassing redirect after an
		// administrator accesses this page with their session cookie.
		w.Header().Set("Cache-Control", "no-store")
		if entry.DownloadPassphrase.Empty() || isAuthenticated(r.Context()) {
			http.Redirect(w, r, entryDownloadPath(entry.ID), http.StatusFound)
			return
		}

		renderTemplate(w, t, struct {
			commonProps
			IncorrectPassphrase bool
		}{
			commonProps:         makeCommonProps("FemtoShare - Download", r.Context()),
			IncorrectPassphrase: false,
		})
	}
}

func (s Server) entryUnlockPost() http.HandlerFunc {
	t := parseTemplates("templates/pages/entry-unlock.html")
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		r.Body = http.MaxBytesReader(w, r.Body, maxEntryUnlockRequestBytes)
		unlockRequest, err := parseEntryUnlockRequest(r)
		if err != nil && !errors.Is(err, femtoshare.ErrInvalidPassphrase) {
			http.Error(w, "invalid passphrase form", http.StatusBadRequest)
			return
		}

		entry, err := s.store.GetEntryMetadata(unlockRequest.EntryID)
		if _, ok := errors.AsType[store.EntryNotFoundError](err); ok {
			http.Error(w, "entry not found", http.StatusNotFound)
			return
		} else if err != nil {
			log.Printf("error retrieving entry with id %v: %v", unlockRequest.EntryID, err)
			http.Error(w, "failed to retrieve entry", http.StatusInternalServerError)
			return
		}

		if entry.DownloadPassphrase.Empty() || isAuthenticated(r.Context()) {
			http.Redirect(w, r, entryDownloadPath(entry.ID), http.StatusFound)
			return
		}

		// If password is incorrect, serve unlock page with error message.
		if !entry.DownloadPassphrase.Equal(unlockRequest.Passphrase) {
			w.WriteHeader(http.StatusUnauthorized)
			renderTemplate(w, t, struct {
				commonProps
				IncorrectPassphrase bool
			}{
				commonProps:         makeCommonProps("FemtoShare - Download", r.Context()),
				IncorrectPassphrase: true,
			})
			return
		}

		// If password is correct, serve the content.
		s.serveEntryContent(w, r, entry)
	}
}

func parseEntryUnlockRequest(r *http.Request) (entryUnlockRequest, error) {
	id, err := femtoshare.EntryIDFromString(mux.Vars(r)["id"])
	if err != nil {
		return entryUnlockRequest{}, err
	}
	if err := r.ParseForm(); err != nil {
		return entryUnlockRequest{}, err
	}
	passphrase, err := femtoshare.NewDownloadPassphrase(r.PostForm.Get("passphrase"))
	if err != nil {
		return entryUnlockRequest{EntryID: id}, err
	}
	return entryUnlockRequest{
		EntryID:    id,
		Passphrase: passphrase,
	}, nil
}

func entryDownloadPath(id femtoshare.EntryID) string {
	return "/-" + id.String()
}

func entryUnlockPath(id femtoshare.EntryID) string {
	return entryDownloadPath(id) + "/unlock"
}

func (s Server) serveEntryContent(w http.ResponseWriter, r *http.Request, entry femtoshare.UploadMetadata) {
	if entry.Filename != "" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`filename="%s"`, entry.Filename))
	}

	contentType := entry.ContentType
	if contentType == "" || contentType == "application/octet-stream" {
		if inferred, err := inferContentTypeFromFilename(entry.Filename); err == nil {
			contentType = inferred
		}
	}
	w.Header().Set("Content-Type", contentType.String())

	// Serve the response in a sandbox so that an uploaded HTML or SVG file
	// cannot run scripts in the server's origin.
	policy := func() string {
		// Parse the media type instead of matching a prefix of the raw header so
		// that a malformed Content-Type, which browsers would ignore and sniff,
		// keeps the strict policy.
		mediaType, _, err := mime.ParseMediaType(contentType.String())
		if err == nil && (strings.HasPrefix(mediaType, "audio/") || strings.HasPrefix(mediaType, "video/")) {
			// Browser-generated media players need their original origin for media
			// requests. The sandbox still blocks scripts from running.
			return "sandbox allow-same-origin"
		}
		return "sandbox"
	}()
	w.Header().Set("Content-Security-Policy", policy)

	entryFile, err := s.store.ReadEntryFile(entry.ID)
	if err != nil {
		log.Printf("error retrieving entry data with id %v: %v", entry.ID, err)
		http.Error(w, "failed to retrieve entry", http.StatusInternalServerError)
		return
	}

	labeled, err := labelUTF8Text(contentType, entryFile)
	if err != nil {
		log.Printf("error reading entry data with id %v: %v", entry.ID, err)
		http.Error(w, "failed to retrieve entry", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", labeled.String())

	http.ServeContent(w, r, entry.Filename.String(), entry.Uploaded, entryFile)

	if err := recordDownload(s.store, entry.ID, s.now(), r.RemoteAddr, r.Header.Get("User-Agent")); err != nil {
		log.Printf("failed to record download of file %s: %v", entry.ID.String(), err)
	}
}

// labelUTF8Text adds a UTF-8 charset to a text content type that has none,
// when the data holds UTF-8 characters beyond ASCII. Browsers decode unlabeled
// text with a legacy encoding, which garbles emoji and accented letters.
func labelUTF8Text(contentType femtoshare.ContentType, data io.ReadSeeker) (femtoshare.ContentType, error) {
	mediaType, params, err := mime.ParseMediaType(contentType.String())
	if err != nil || !strings.HasPrefix(mediaType, "text/") {
		return contentType, nil
	}
	if _, ok := params["charset"]; ok {
		return contentType, nil
	}

	sample, err := io.ReadAll(io.LimitReader(data, maxCharsetSampleBytes))
	if err != nil {
		return contentType, fmt.Errorf("failed to read text sample: %w", err)
	}
	if _, err := data.Seek(0, io.SeekStart); err != nil {
		return contentType, fmt.Errorf("failed to rewind after text sample: %w", err)
	}

	if !isNonASCIIUTF8(sample, len(sample) == maxCharsetSampleBytes) {
		return contentType, nil
	}
	params["charset"] = "utf-8"
	return femtoshare.ContentType(mime.FormatMediaType(mediaType, params)), nil
}

// isNonASCIIUTF8 reports whether sample is valid UTF-8 with at least one
// character beyond ASCII. A truncated sample may end partway through a
// character.
func isNonASCIIUTF8(sample []byte, truncated bool) bool {
	if truncated {
		for i := 0; i < utf8.UTFMax-1 && len(sample) > 0; i++ {
			if r, size := utf8.DecodeLastRune(sample); r != utf8.RuneError || size > 1 {
				break
			}
			sample = sample[:len(sample)-1]
		}
	}
	if !utf8.Valid(sample) {
		return false
	}
	for _, b := range sample {
		if b >= utf8.RuneSelf {
			return true
		}
	}
	return false
}

func inferContentTypeFromFilename(f femtoshare.Filename) (femtoshare.ContentType, error) {
	// For files that modern browser can play natively, infer the content type if
	// none was specified at upload time.
	if mimetype := mime.TypeByExtension(filepath.Ext(f.String())); mimetype != "" {
		return femtoshare.ContentType(mimetype), nil
	}
	return femtoshare.ContentType(""), errors.New("could not infer content type from filename")
}

func recordDownload(db Store, id femtoshare.EntryID, t time.Time, remoteAddr, userAgent string) error {
	ip, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		ip = remoteAddr
	}

	return db.InsertEntryDownload(id, femtoshare.DownloadRecord{
		Time:      t,
		ClientIP:  ip,
		UserAgent: userAgent,
	})
}
