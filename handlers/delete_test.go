package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cmyksoda/femtoshare/femtoshare"
	"github.com/cmyksoda/femtoshare/garbagecollect"
	"github.com/cmyksoda/femtoshare/handlers"
	"github.com/cmyksoda/femtoshare/store"
	"github.com/cmyksoda/femtoshare/store/test_sqlite"
	"github.com/cmyksoda/femtoshare/testutil"
)

var nilSpaceCheckFunc handlers.SpaceCheckFunc
var nilGarbageCollector *garbagecollect.Collector
var nilConversionStateFunc handlers.ConversionStateFunc

func TestDeleteExistingFile(t *testing.T) {
	dataStore := test_sqlite.New(t)
	fileContents := "dummy data"
	dataStore.InsertEntry(strings.NewReader(fileContents),
		femtoshare.UploadMetadata{
			ID:       femtoshare.MustCreateEntryID("hR87apiUCj"),
			Uploaded: mustParseTime("2023-01-01T00:00:00Z"),
			Expires:  testutil.MustParseExpirationTime(t, "2024-01-01T00:00:00Z"),
			Size:     mustParseFileSize(len(fileContents)),
		})
	s := handlers.New(mockAuthenticator{}, &dataStore, nilSpaceCheckFunc, nilGarbageCollector, nilConversionStateFunc, time.Now)

	req := httptest.NewRequest(http.MethodDelete, "/api/entry/hR87apiUCj", nil)

	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)
	res := rec.Result()

	if status := res.StatusCode; status != http.StatusOK {
		t.Fatalf("DELETE /api/entry returned wrong status code: got %v want %v",
			status, http.StatusOK)
	}

	_, err := dataStore.GetEntryMetadata(femtoshare.MustCreateEntryID("hR87apiUCj"))
	if _, ok := err.(store.EntryNotFoundError); !ok {
		t.Fatalf("expected entry %v to be deleted", femtoshare.MustCreateEntryID("hR87apiUCj"))
	}
}

func TestDeleteNonExistentFile(t *testing.T) {
	dataStore := test_sqlite.New(t)
	s := handlers.New(mockAuthenticator{}, &dataStore, nilSpaceCheckFunc, nilGarbageCollector, nilConversionStateFunc, time.Now)

	req := httptest.NewRequest(http.MethodDelete, "/api/entry/hR87apiUCj", nil)

	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)
	res := rec.Result()

	// File doesn't exist, but there's no error for deleting a non-existent file.
	if status := res.StatusCode; status != http.StatusOK {
		t.Fatalf("DELETE /api/entry returned wrong status code: got %v want %v",
			status, http.StatusOK)
	}
}

func TestDeleteInvalidEntryID(t *testing.T) {
	dataStore := test_sqlite.New(t)
	s := handlers.New(mockAuthenticator{}, &dataStore, nilSpaceCheckFunc, nilGarbageCollector, nilConversionStateFunc, time.Now)

	req := httptest.NewRequest(http.MethodDelete, "/api/entry/invalid-entry-id", nil)

	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)
	res := rec.Result()

	// File doesn't exist, but there's no error for deleting a non-existent file.
	if status := res.StatusCode; status != http.StatusBadRequest {
		t.Fatalf("DELETE /api/entry returned wrong status code: got %v want %v",
			status, http.StatusBadRequest)
	}
}
