package handlers

import (
	"errors"
	"sync"

	"github.com/cmyksoda/femtoshare/femtoshare"
)

var errParallelGuestUpload = errors.New("parallel uploads are forbidden on this guest link")

type guestLinkStore interface {
	GetGuestLink(femtoshare.GuestLinkID) (femtoshare.GuestLink, error)
}

// For guests that have upload limits, claim exclusive access to prevent
// parallel uploads from exceeding the limit. Claims are local to one Server.
type guestUploadOrchestrator struct {
	store  guestLinkStore
	mu     sync.Mutex
	active map[femtoshare.GuestLinkID]struct{}
}

func newGuestUploadOrchestrator(store guestLinkStore) *guestUploadOrchestrator {
	return &guestUploadOrchestrator{
		store:  store,
		active: make(map[femtoshare.GuestLinkID]struct{}),
	}
}

// tryAcquire claims exclusive access to a guest link without waiting. It returns
// nil and false if the link is already claimed; otherwise, the caller must invoke
// the returned release function once when the upload finishes or fails.
func (locks *guestUploadOrchestrator) tryAcquire(id femtoshare.GuestLinkID) (func(), bool) {
	locks.mu.Lock()
	defer locks.mu.Unlock()
	if _, active := locks.active[id]; active {
		return nil, false
	}
	locks.active[id] = struct{}{}
	return func() {
		locks.mu.Lock()
		defer locks.mu.Unlock()
		delete(locks.active, id)
	}, true
}

// acquire retrieves a guest link and claims exclusive access if it has an upload
// count limit, rejecting an existing claim with errParallelGuestUpload. Limited
// links are refreshed after claiming access. On success, the caller must invoke
// the returned release function, which does nothing for unlimited links.
func (locks *guestUploadOrchestrator) acquire(id femtoshare.GuestLinkID) (femtoshare.GuestLink, func(), error) {
	gl, err := locks.store.GetGuestLink(id)
	if err != nil {
		return femtoshare.GuestLink{}, nil, err
	}
	if gl.MaxFileUploads == femtoshare.GuestUploadUnlimitedFileUploads {
		return gl, func() {}, nil
	}

	unlock, acquired := locks.tryAcquire(id)
	if !acquired {
		return femtoshare.GuestLink{}, nil, errParallelGuestUpload
	}
	// Another upload may have finished after the initial lookup but before this
	// request claimed access. Only the refreshed link may authorize the request.
	gl, err = locks.store.GetGuestLink(id)
	if err != nil {
		unlock()
		return femtoshare.GuestLink{}, nil, err
	}
	return gl, unlock, nil
}
