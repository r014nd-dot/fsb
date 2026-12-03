// Package config loads fsb settings from an env file and the process environment.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	APIID    int
	APIHash  string
	BotToken string
	// LogChannel is the bare channel ID (LOG_CHANNEL without the -100 prefix).
	LogChannel int64

	Dev            bool
	Port           int
	Host           string
	HashLength     int
	UsePublicIP    bool
	UseSessionFile bool
	SessionFile    string

	StreamConcurrency int
	StreamBufferCount int
	StreamTimeout     time.Duration
	StreamMaxRetries  int
}

// Load reads path (if it exists) and overlays the process environment on top of it.
func Load(path string) (*Config, error) {
	values := map[string]string{}
	f, err := os.Open(path)
	switch {
	case err == nil:
		values, err = ParseEnv(f)
		f.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	case !errors.Is(err, os.ErrNotExist):
		return nil, err
	}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			values[k] = v
		}
	}
	return FromMap(values)
}

// ParseEnv parses KEY=VALUE lines, ignoring blanks and # comments.
func ParseEnv(r io.Reader) (map[string]string, error) {
	values := map[string]string{}
	sc := bufio.NewScanner(r)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("line %d: expected KEY=VALUE", n)
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		values[strings.TrimSpace(k)] = v
	}
	return values, sc.Err()
}

func FromMap(m map[string]string) (*Config, error) {
	p := parser{m: m}
	c := &Config{
		APIID:             p.int("API_ID", 0),
		APIHash:           p.str("API_HASH", ""),
		BotToken:          p.str("BOT_TOKEN", ""),
		Dev:               p.bool("DEV", false),
		Port:              p.int("PORT", 8080),
		Host:              strings.TrimRight(p.str("HOST", ""), "/"),
		HashLength:        p.int("HASH_LENGTH", 6),
		UsePublicIP:       p.bool("USE_PUBLIC_IP", false),
		UseSessionFile:    p.bool("USE_SESSION_FILE", true),
		SessionFile:       p.str("SESSION_FILE", "fsb.session"),
		StreamConcurrency: p.int("STREAM_CONCURRENCY", 4),
		StreamBufferCount: p.int("STREAM_BUFFER_COUNT", 8),
		StreamTimeout:     time.Duration(p.int("STREAM_TIMEOUT_SEC", 30)) * time.Second,
		StreamMaxRetries:  p.int("STREAM_MAX_RETRIES", 3),
	}
	c.LogChannel = p.channel("LOG_CHANNEL")
	if err := errors.Join(p.errs...); err != nil {
		return nil, err
	}
	return c, c.validate()
}

func (c *Config) validate() error {
	var errs []error
	check := func(ok bool, msg string) {
		if !ok {
			errs = append(errs, errors.New(msg))
		}
	}
	check(c.APIID > 0, "API_ID is required")
	check(c.APIHash != "", "API_HASH is required")
	check(c.BotToken != "", "BOT_TOKEN is required")
	check(c.LogChannel > 0, "LOG_CHANNEL is required (e.g. -1001234567890)")
	check(c.Port > 0 && c.Port < 65536, "PORT must be 1-65535")
	check(c.HashLength >= 4 && c.HashLength <= 64, "HASH_LENGTH must be 4-64")
	check(c.StreamConcurrency >= 1, "STREAM_CONCURRENCY must be >= 1")
	check(c.StreamBufferCount >= 1, "STREAM_BUFFER_COUNT must be >= 1")
	check(c.StreamTimeout >= time.Second, "STREAM_TIMEOUT_SEC must be >= 1")
	check(c.StreamMaxRetries >= 0, "STREAM_MAX_RETRIES must be >= 0")
	check(!c.UseSessionFile || c.SessionFile != "", "SESSION_FILE must not be empty")
	return errors.Join(errs...)
}

type parser struct {
	m    map[string]string
	errs []error
}

func (p *parser) str(key, def string) string {
	if v, ok := p.m[key]; ok && v != "" {
		return v
	}
	return def
}

func (p *parser) int(key string, def int) int {
	v := p.str(key, "")
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		p.errs = append(p.errs, fmt.Errorf("%s: %q is not an integer", key, v))
	}
	return n
}

func (p *parser) bool(key string, def bool) bool {
	v := p.str(key, "")
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		p.errs = append(p.errs, fmt.Errorf("%s: %q is not a boolean", key, v))
	}
	return b
}

// channel accepts both -100<id> (Bot API style) and a bare <id>.
func (p *parser) channel(key string) int64 {
	v := p.str(key, "")
	if v == "" || v == "-100" {
		return 0
	}
	n, err := strconv.ParseInt(strings.TrimPrefix(v, "-100"), 10, 64)
	if err != nil || n <= 0 {
		p.errs = append(p.errs, fmt.Errorf("%s: %q is not a channel ID", key, v))
		return 0
	}
	return n
}
