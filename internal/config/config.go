// Package config stores playback preferences and credential-free stream history.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const historyLimit = 50

var ErrCannotPreserve = errors.New("无法保留原配置")

type Stream struct {
	URL              string    `json:"url"`
	Username         string    `json:"username,omitempty"`
	RequiresPassword bool      `json:"requires_password,omitempty"`
	RequiresFullURL  bool      `json:"requires_full_url,omitempty"`
	LastPlayed       time.Time `json:"last_played"`
}

type Input struct {
	Stream
	PlaybackURL string
	Password    string
}

type Settings struct {
	Version       int      `json:"version"`
	Volume        int      `json:"volume"`
	Muted         bool     `json:"muted"`
	AutoPlay      bool     `json:"auto_play"`
	AutoReconnect bool     `json:"auto_reconnect"`
	Transport     string   `json:"transport"`
	CacheMS       int      `json:"cache_ms"`
	LastURL       string   `json:"last_url,omitempty"`
	History       []Stream `json:"history"`
}

func Defaults() Settings {
	return Settings{Version: 1, Volume: 80, AutoPlay: true, AutoReconnect: true, Transport: "tcp", CacheMS: 300}
}

func Path() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "RTSPPlayer", "config.json"), nil
}

// Parse keeps the exact URL for playback and removes credentials from history.
// Only recognized selectors with simple values can be restored from a query.
func Parse(address string) (Input, error) {
	address = strings.TrimSpace(address)
	parsed, err := url.Parse(address)
	if err != nil || parsed.Scheme != "rtsp" || parsed.Hostname() == "" ||
		parsed.Fragment != "" || strings.ContainsAny(address, "\r\n\x00") {
		return Input{}, errors.New("请输入有效的 rtsp:// 地址")
	}
	input := Input{}
	if parsed.User != nil {
		input.Username = parsed.User.Username()
		input.Password, _ = parsed.User.Password()
		if strings.ContainsRune(input.Username+input.Password, 0) {
			return Input{}, errors.New("用户名或密码包含无效字符")
		}
		input.RequiresPassword = input.Username != ""
		parsed.User = nil
	}
	input.PlaybackURL = parsed.String()
	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil {
		return Input{}, errors.New("RTSP 地址的查询参数无效")
	}
	for key, values := range query {
		if !safeSelector(key, values) {
			query.Del(key)
			input.RequiresFullURL = true
		}
	}
	if input.RequiresFullURL {
		parsed.RawQuery = query.Encode()
		parsed.ForceQuery = false
	}
	input.URL = parsed.String()
	return input, nil
}

func safeSelector(key string, values []string) bool {
	switch strings.ToLower(key) {
	case "channel", "subtype", "stream", "profile", "trackid":
	default:
		return false
	}
	for _, value := range values {
		switch strings.ToLower(value) {
		case "main", "sub", "mainstream", "substream":
			continue
		}
		if _, err := strconv.ParseUint(value, 10, 20); err != nil || len(value) > 6 {
			return false
		}
	}
	return true
}

func (s Settings) LastStream() (Stream, bool) {
	for _, stream := range s.History {
		if stream.URL == s.LastURL {
			return stream, true
		}
	}
	return Stream{}, false
}

func (s *Settings) Record(stream Stream) {
	stream.LastPlayed = time.Now()
	s.Forget(stream.URL)
	s.History = slices.Insert(s.History, 0, stream)
	if len(s.History) > historyLimit {
		s.History = s.History[:historyLimit]
	}
	s.LastURL = stream.URL
}

func (s *Settings) Forget(address string) {
	s.History = slices.DeleteFunc(s.History, func(saved Stream) bool { return saved.URL == address })
	if s.LastURL == address {
		s.LastURL = ""
	}
}

func Load(path string) (Settings, error) {
	settings := Defaults()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return settings, nil
	}
	if err != nil {
		return settings, err
	}
	if json.Unmarshal(data, &settings) != nil || settings.Version != 1 || strings.TrimSpace(string(data)) == "null" {
		backup := fmt.Sprintf("%s.invalid-%d", path, time.Now().UnixNano())
		if err := os.Rename(path, backup); err != nil {
			return Defaults(), fmt.Errorf("%w: %w", ErrCannotPreserve, err)
		}
		return Defaults(), errors.New("配置损坏，已保留原文件并加载默认设置")
	}
	settings.Volume = min(max(settings.Volume, 0), 100)
	settings.CacheMS = min(max(settings.CacheMS, 50), 5000)
	if settings.Transport != "udp" {
		settings.Transport = "tcp"
	}
	settings.sanitize()
	return settings, nil
}

func (s *Settings) sanitize() {
	clean := make([]Stream, 0, min(len(s.History), historyLimit))
	seen := make(map[string]bool)
	for _, stream := range s.History {
		input, err := Parse(stream.URL)
		if err != nil || seen[input.URL] {
			continue
		}
		stream.URL = input.URL
		stream.RequiresFullURL = stream.RequiresFullURL || input.RequiresFullURL
		stream.RequiresPassword = stream.RequiresPassword || input.RequiresPassword
		if stream.Username == "" {
			stream.Username = input.Username
		}
		clean = append(clean, stream)
		seen[stream.URL] = true
		if len(clean) == historyLimit {
			break
		}
	}
	s.History = clean
	last, err := Parse(s.LastURL)
	s.LastURL = ""
	if err == nil && seen[last.URL] {
		s.LastURL = last.URL
	}
}

func Save(path string, settings Settings) error {
	settings.sanitize()
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(directory, "config-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	err = encoder.Encode(settings)
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
