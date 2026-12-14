package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

var identifier = regexp.MustCompile(`^[a-fA-F0-9]{8}(-[a-fA-F0-9]{4}){3}-[a-fA-F0-9]{12}$`)

type server struct {
	communityURL string
	key          string
	secret       string
	client       *http.Client
}

type voiceGrant struct {
	Room              string   `json:"room"`
	RoomJoin          bool     `json:"roomJoin"`
	CanSubscribe      bool     `json:"canSubscribe"`
	CanPublish        bool     `json:"canPublish"`
	CanPublishData    bool     `json:"canPublishData"`
	CanPublishSources []string `json:"canPublishSources"`
}

func main() {
	s := server{
		communityURL: strings.TrimRight(os.Getenv("COMMUNITY_URL"), "/"),
		key:          os.Getenv("LIVEKIT_API_KEY"),
		secret:       os.Getenv("LIVEKIT_API_SECRET"),
		client:       &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }},
	}
	if s.communityURL == "" || s.key == "" || len(s.secret) < 32 {
		log.Fatal("COMMUNITY_URL, LIVEKIT_API_KEY and LIVEKIT_API_SECRET (at least 32 characters) are required")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/voice/{channel_id}/join", s.join)
	httpServer := http.Server{
		Addr: ":8089", Handler: mux, ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: time.Minute,
	}
	log.Fatal(httpServer.ListenAndServe())
}

func (s server) join(w http.ResponseWriter, r *http.Request) {
	userID := strings.ToLower(r.Header.Get("X-User-ID"))
	if !identifier.MatchString(userID) {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	channelID := strings.ToLower(r.PathValue("channel_id"))
	if !identifier.MatchString(channelID) {
		http.Error(w, "invalid channel", http.StatusBadRequest)
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, s.communityURL+"/internal/voice/"+channelID, nil)
	if err != nil {
		http.Error(w, "voice service unavailable", http.StatusServiceUnavailable)
		return
	}
	req.Header.Set("X-User-ID", userID)
	resp, err := s.client.Do(req)
	if err != nil {
		http.Error(w, "voice service unavailable", http.StatusServiceUnavailable)
		return
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound, http.StatusForbidden:
		http.Error(w, "voice channel unavailable", resp.StatusCode)
		return
	case http.StatusOK:
	default:
		http.Error(w, "voice service unavailable", http.StatusServiceUnavailable)
		return
	}
	var access struct {
		CanSpeak bool `json:"can_speak"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&access); err != nil {
		http.Error(w, "invalid voice access response", http.StatusServiceUnavailable)
		return
	}
	token, err := s.issueToken(userID, channelID, access.CanSpeak)
	if err != nil {
		http.Error(w, "could not issue voice token", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{"token": token, "can_speak": access.CanSpeak, "can_use_camera": access.CanSpeak})
}

func (s server) issueToken(userID, channelID string, canSpeak bool) (string, error) {
	now := time.Now()
	claims := struct {
		Issuer    string     `json:"iss"`
		Subject   string     `json:"sub"`
		NotBefore int64      `json:"nbf"`
		Expires   int64      `json:"exp"`
		Video     voiceGrant `json:"video"`
	}{
		Issuer: s.key, Subject: userID, NotBefore: now.Add(-5 * time.Second).Unix(), Expires: now.Add(5 * time.Minute).Unix(),
		Video: voiceGrant{Room: channelID, RoomJoin: true, CanSubscribe: true, CanPublish: canSpeak, CanPublishSources: []string{"microphone", "camera"}},
	}
	body, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	encoding := base64.RawURLEncoding
	payload := encoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`)) + "." + encoding.EncodeToString(body)
	mac := hmac.New(sha256.New, []byte(s.secret))
	_, _ = mac.Write([]byte(payload))
	return payload + "." + encoding.EncodeToString(mac.Sum(nil)), nil
}
