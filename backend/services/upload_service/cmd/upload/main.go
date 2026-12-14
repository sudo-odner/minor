package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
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
	s := storage{root: root, communityURL: os.Getenv("COMMUNITY_URL"), client: &http.Client{Timeout: 3 * time.Second}}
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
	directory := filepath.Join(s.root, userID)
	if channel != "" {
		if !s.channelAccess(w, r, channel, userID, "attach") {
			return
		}
		directory = filepath.Join(s.root, "channels", channel)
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
	userDir := directory
	if err := os.MkdirAll(userDir, 0700); err != nil {
		http.Error(w, "storage unavailable", http.StatusInternalServerError)
		return
	}
	staging, err := os.MkdirTemp(userDir, ".upload-")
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
	info := metadata{ID: id, Name: part.FileName(), Size: size, URL: "/api/v1/uploads/" + id}
	if channel != "" {
		info.Owner = userID
		info.URL = "/api/v1/uploads/channels/" + channel + "/" + id
	}
	data, err := json.Marshal(info)
	if err == nil {
		err = os.WriteFile(filepath.Join(staging, "metadata.json"), data, 0600)
	}
	if err == nil {
		err = os.Rename(staging, filepath.Join(userDir, id))
	}
	if err != nil {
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
	dir := filepath.Join(s.root, userID, id)
	if channel != "" {
		if !s.channelAccess(w, r, channel, userID, "read") {
			return
		}
		dir = filepath.Join(s.root, "channels", channel, id)
	}
	data, err := os.ReadFile(filepath.Join(dir, "metadata.json"))
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	var info metadata
	if err != nil || json.Unmarshal(data, &info) != nil {
		http.Error(w, "storage unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": info.Name}))
	http.ServeFile(w, r, filepath.Join(dir, "data"))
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
	data, err := os.ReadFile(filepath.Join(s.root, "channels", channel, id, "metadata.json"))
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	var info metadata
	if err != nil || json.Unmarshal(data, &info) != nil {
		http.Error(w, "storage unavailable", http.StatusInternalServerError)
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
