package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/minio/minio-go/v7"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

const maxFileSize = 10 << 20

var (
	userIDPattern = regexp.MustCompile(`^[a-fA-F0-9]{8}(-[a-fA-F0-9]{4}){3}-[a-fA-F0-9]{12}$`)
	fileIDPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)
)

type storage struct {
	root         string
	objects      *objectStorage
	communityURL string
	client       *http.Client
}

type metadata struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Size  int64  `json:"size"`
	Owner string `json:"owner,omitempty"`
	URL   string `json:"url"`
}

func main() {
	root := os.Getenv("UPLOAD_ROOT")
	if root == "" {
		root = "./uploads"
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	objects, err := openObjectStorage(ctx)
	cancel()
	if err != nil {
		log.Fatal(err)
	}
	s := storage{root: root, objects: objects, communityURL: os.Getenv("COMMUNITY_URL"), client: &http.Client{Timeout: 3 * time.Second}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/uploads/health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /api/v1/uploads", s.upload)
	mux.HandleFunc("GET /api/v1/uploads/{id}", s.download)
	mux.HandleFunc("POST /api/v1/uploads/channels/{channel}", s.upload)
	mux.HandleFunc("GET /api/v1/uploads/channels/{channel}/{id}", s.download)
	mux.HandleFunc("GET /internal/attachments/{channel}/{id}", s.attachmentMetadata)
	server := http.Server{
		Addr: ":8088", Handler: mux, ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: time.Minute,
	}
	log.Fatal(server.ListenAndServe())
}

func (s storage) upload(w http.ResponseWriter, r *http.Request) {
	userID := r.Header.Get("X-User-ID")
	if !userIDPattern.MatchString(userID) {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	channel := r.PathValue("channel")
	prefix := userID
	if channel != "" {
		if !s.channelAccess(w, r, channel, userID, "attach") {
			return
		}
		prefix = "channels/" + channel
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxFileSize+(64<<10))
	reader, err := r.MultipartReader()
	if err != nil {
		http.Error(w, "expected multipart form data", http.StatusBadRequest)
		return
	}
	part, err := reader.NextPart()
	if err != nil || part.FormName() != "file" || part.FileName() == "" {
		http.Error(w, "expected file field", http.StatusBadRequest)
		return
	}
	var identifier [16]byte
	rand.Read(identifier[:])
	id := hex.EncodeToString(identifier[:])
	key := prefix + "/" + id
	userDir := filepath.Join(s.root, prefix)
	stagingRoot := ""
	if s.objects == nil {
		stagingRoot = userDir
		err = os.MkdirAll(userDir, 0700)
	}
	if err != nil {
		http.Error(w, "storage unavailable", http.StatusInternalServerError)
		return
	}
	staging, err := os.MkdirTemp(stagingRoot, ".upload-")
	if err != nil {
		http.Error(w, "storage unavailable", http.StatusInternalServerError)
		return
	}
	defer os.RemoveAll(staging)
	file, err := os.OpenFile(filepath.Join(staging, "data"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		http.Error(w, "storage unavailable", http.StatusInternalServerError)
		return
	}
	size, err := io.Copy(file, io.LimitReader(part, maxFileSize+1))
	closeErr := file.Close()
	var tooLarge *http.MaxBytesError
	if size > maxFileSize || errors.As(err, &tooLarge) {
		http.Error(w, "file exceeds 10 MiB", http.StatusRequestEntityTooLarge)
		return
	}
	if err != nil || closeErr != nil {
		http.Error(w, "file could not be stored", http.StatusInternalServerError)
		return
	}
	info := fileMetadata(key, part.FileName(), size)
	if channel != "" {
		info.Owner = userID
	}
	data, err := json.Marshal(info)
	if err == nil {
		err = s.save(r.Context(), staging, userDir, key, data, info)
	}
	if err != nil {
		log.Printf("store attachment: %v", err)
		http.Error(w, "file could not be stored", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Location", info.URL)
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write(data)
}

func (s storage) download(w http.ResponseWriter, r *http.Request) {
	userID := r.Header.Get("X-User-ID")
	if !userIDPattern.MatchString(userID) {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	id := r.PathValue("id")
	if !fileIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	channel := r.PathValue("channel")
	key := userID + "/" + id
	if channel != "" {
		if !s.channelAccess(w, r, channel, userID, "read") {
			return
		}
		key = "channels/" + channel + "/" + id
	}
	info, remote, err := s.find(r.Context(), key)
	if !writeStorageError(w, r, err) {
		return
	}
	if remote {
		file, err := s.objects.client.GetObject(r.Context(), s.objects.bucket, key, minio.GetObjectOptions{})
		if !writeStorageError(w, r, err) {
			return
		}
		defer file.Close()
		setDownloadHeaders(w, info.Name)
		http.ServeContent(w, r, info.Name, time.Time{}, file)
		return
	}
	setDownloadHeaders(w, info.Name)
	http.ServeFile(w, r, filepath.Join(s.root, key, "data"))
}

func setDownloadHeaders(w http.ResponseWriter, name string) {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
}

func (s storage) channelAccess(w http.ResponseWriter, r *http.Request, channel, userID, action string) bool {
	if !userIDPattern.MatchString(channel) {
		http.NotFound(w, r)
		return false
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, s.communityURL+"/internal/files/"+channel+"/"+action, nil)
	if err == nil {
		req.Header.Set("X-User-ID", userID)
		var response *http.Response
		response, err = s.client.Do(req)
		if err == nil {
			defer response.Body.Close()
			switch response.StatusCode {
			case http.StatusNoContent:
				return true
			case http.StatusForbidden:
				http.Error(w, "channel access denied", http.StatusForbidden)
				return false
			case http.StatusNotFound:
				http.NotFound(w, r)
				return false
			}
		}
	}
	http.Error(w, "channel access unavailable", http.StatusServiceUnavailable)
	return false
}

func (s storage) attachmentMetadata(w http.ResponseWriter, r *http.Request) {
	channel, id := r.PathValue("channel"), r.PathValue("id")
	if !userIDPattern.MatchString(channel) || !fileIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	info, _, err := s.find(r.Context(), "channels/"+channel+"/"+id)
	if !writeStorageError(w, r, err) {
		return
	}
	if info.Owner != r.Header.Get("X-User-ID") {
		http.NotFound(w, r)
		return
	}
	info.Owner = ""
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(info)
}

func (s storage) save(ctx context.Context, staging, userDir, key string, data []byte, info metadata) error {
	if s.objects != nil {
		file, err := os.Open(filepath.Join(staging, "data"))
		if err != nil {
			return err
		}
		defer file.Close()
		return s.objects.put(ctx, key, file, info)
	}
	if err := os.WriteFile(filepath.Join(staging, "metadata.json"), data, 0600); err != nil {
		return err
	}
	return os.Rename(staging, filepath.Join(userDir, info.ID))
}

func (s storage) find(ctx context.Context, key string) (metadata, bool, error) {
	if s.objects != nil {
		info, err := s.objects.stat(ctx, key)
		if !errors.Is(err, os.ErrNotExist) {
			return info, true, err
		}
	}
	var info metadata
	data, err := os.ReadFile(filepath.Join(s.root, key, "metadata.json"))
	if err == nil {
		err = json.Unmarshal(data, &info)
	}
	return info, false, err
}

func writeStorageError(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, os.ErrNotExist):
		http.NotFound(w, r)
	default:
		log.Printf("read attachment: %v", err)
		http.Error(w, "storage unavailable", http.StatusServiceUnavailable)
	}
	return false
}
