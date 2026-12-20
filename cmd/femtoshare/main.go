package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	gorilla "github.com/mtlynch/gorilla-handlers"

	"github.com/cmyksoda/femtoshare/femtoshare"
	"github.com/cmyksoda/femtoshare/garbagecollect"
	"github.com/cmyksoda/femtoshare/handlers"
	"github.com/cmyksoda/femtoshare/handlers/auth/shared_secret"
	"github.com/cmyksoda/femtoshare/space"
	"github.com/cmyksoda/femtoshare/store/sqlite"
	"github.com/cmyksoda/femtoshare/transcode"
)

// transcodingStore queues every uploaded video for conversion once it's saved.
type transcodingStore struct {
	*sqlite.Store
	videoQueue *transcode.Queue
}

func (s transcodingStore) InsertEntry(reader io.Reader, metadata femtoshare.UploadMetadata) error {
	if err := s.Store.InsertEntry(reader, metadata); err != nil {
		return err
	}
	if transcode.IsVideo(metadata.ContentType) {
		s.videoQueue.Enqueue(metadata.ID)
	}
	return nil
}

func main() {
	log.SetFlags(log.LstdFlags | log.Llongfile)
	log.Print("starting femtoshare server")

	dbPath := flag.String("db", "data/store.db", "path to database")
	flag.Parse()

	dbDir := filepath.Dir(*dbPath)

	ensureDirExists(dbDir)

	authenticator, err := sharedSecretFromEnv()
	if err != nil {
		log.Fatalf("failed to read shared secret: %v", err)
	}

	store := sqlite.New(sqlite.Params{
		Path:                  *dbPath,
		OptimizeForLitestream: isLitestreamEnabled(),
		Now:                   time.Now,
	})

	spaceChecker := space.NewChecker(*dbPath, &store)

	collector := garbagecollect.NewCollector(store)
	gc := garbagecollect.NewScheduler(&collector, 7*time.Hour)
	gc.StartAsync()

	videoQueue := transcode.NewQueue(&store)
	if err := videoQueue.EnqueueExistingVideos(); err != nil {
		log.Printf("failed to queue existing videos for conversion: %v", err)
	}

	server := handlers.New(authenticator, transcodingStore{&store, videoQueue}, spaceChecker.Check, &collector, videoQueue.State, time.Now)

	// CrossOriginProtection rejects non-safe cross-origin requests to prevent CSRF.
	protectedRouter := http.NewCrossOriginProtection().Handler(server.Router())
	h := gorilla.LoggingHandler(os.Stdout, protectedRouter)
	if os.Getenv("PS_BEHIND_PROXY") != "" {
		h = gorilla.ProxyIPHeadersHandler(h)
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "4001"
	}
	hostname, err := os.Hostname()
	if err != nil {
		hostname = "localhost"
	}

	stop := setupSignalHandler()
	httpSrv := http.Server{Addr: fmt.Sprintf(":%s", port), Handler: h}
	go func() {
		log.Printf("listening on http://%s:%s", hostname, port)
		log.Printf("http server exit: %s", httpSrv.ListenAndServe())
	}()
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	err = httpSrv.Shutdown(ctx)
	cancel()
	if err != nil {
		log.Fatal(err)
	}
}

func sharedSecretFromEnv() (shared_secret.SharedSecretAuthenticator, error) {
	if path := os.Getenv("PS_SHARED_SECRET_FILE"); path != "" {
		return sharedSecretFromFile(path)
	}
	secret := os.Getenv("PS_SHARED_SECRET")
	if secret == "" {
		return shared_secret.SharedSecretAuthenticator{},
			fmt.Errorf("PS_SHARED_SECRET or PS_SHARED_SECRET_FILE must be set")
	}
	passphrase, err := femtoshare.NewPassphrase(secret)
	if err != nil {
		return shared_secret.SharedSecretAuthenticator{}, fmt.Errorf("invalid PS_SHARED_SECRET: %w", err)
	}
	return shared_secret.New(passphrase), nil
}

func sharedSecretFromFile(path string) (shared_secret.SharedSecretAuthenticator, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return shared_secret.SharedSecretAuthenticator{}, fmt.Errorf("failed to read PS_SHARED_SECRET_FILE: %w", err)
	}

	stripped := strings.TrimRight(string(data), "\r\n")
	passphrase, err := femtoshare.NewPassphrase(stripped)
	if err != nil {
		return shared_secret.SharedSecretAuthenticator{}, fmt.Errorf("invalid PS_SHARED_SECRET_FILE: %w", err)
	}
	return shared_secret.New(passphrase), nil
}

func ensureDirExists(dir string) {
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		if err := os.Mkdir(dir, os.ModePerm); err != nil {
			panic(err)
		}
	}
}

func isLitestreamEnabled() bool {
	return os.Getenv("LITESTREAM_BUCKET") != ""
}

func setupSignalHandler() <-chan struct{} {
	stop := make(chan struct{})
	c := make(chan os.Signal, 2)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-c
		close(stop)
		<-c
		os.Exit(1) // second signal. Exit directly.
	}()
	return stop
}
