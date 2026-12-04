package ikuai

import (
	"bytes"
	"crypto/md5"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"time"
)

var (
	ErrSessionExpired = errors.New("iKuai session expired")
	ErrNoPermission   = errors.New("iKuai API permission denied")
)

type Client struct {
	baseURL    string
	username   string
	password   string
	httpClient *http.Client
	mu         sync.Mutex
	session    string
	sessionAt  time.Time
	ttl        time.Duration
}

type callEnvelope struct {
	Code    int             `json:"Code"`
	Message string          `json:"Message"`
	Results json.RawMessage `json:"Results"`
}

func NewClient(baseURL, username, password string, insecureTLS bool, sessionTTL time.Duration) (*Client, error) {
	if strings.TrimSpace(baseURL) == "" {
		return nil, errors.New("IKUAI_URL is required")
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: insecureTLS} //nolint:gosec
	client := &Client{
		baseURL:    strings.TrimRight(baseURL, "/"),
		username:   username,
		password:   password,
		httpClient: &http.Client{Jar: jar, Timeout: 8 * time.Second, Transport: transport},
		ttl:        sessionTTL,
	}
	return client, nil
}

func (c *Client) Login() error {
	digest := md5.Sum([]byte(c.password))
	payload, _ := json.Marshal(map[string]string{
		"username": c.username,
		"passwd":   hex.EncodeToString(digest[:]),
	})
	request, err := http.NewRequest(http.MethodPost, c.baseURL+"/Action/login", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", "iKuaiView")
	response, err := c.httpClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return err
	}
	var envelope callEnvelope
	if err := json.Unmarshal(body, &envelope); err == nil {
		switch envelope.Code {
		case 1008:
			return ErrSessionExpired
		case 1003:
			return ErrNoPermission
		}
	}
	u, _ := url.Parse(c.baseURL)
	for _, cookie := range c.httpClient.Jar.Cookies(u) {
		if cookie.Name == "sess_key" && cookie.Value != "" {
			c.mu.Lock()
			c.session = cookie.Value
			c.sessionAt = time.Now()
			c.mu.Unlock()
			return nil
		}
	}
	return fmt.Errorf("iKuai login failed: sess_key cookie not found")
}

func (c *Client) Call(function string, parameters map[string]any) (any, error) {
	c.mu.Lock()
	expired := c.session == "" || time.Since(c.sessionAt) > c.ttl
	c.mu.Unlock()
	if expired {
		if err := c.Login(); err != nil {
			return nil, err
		}
	}
	result, err := c.callOnce(function, parameters)
	if errors.Is(err, ErrSessionExpired) {
		if loginErr := c.Login(); loginErr != nil {
			return nil, loginErr
		}
		return c.callOnce(function, parameters)
	}
	return result, err
}

func (c *Client) callOnce(function string, parameters map[string]any) (any, error) {
	if parameters == nil {
		parameters = map[string]any{"TYPE": "data,total", "limit": "0,1000"}
	}
	payload, _ := json.Marshal(map[string]any{
		"action":    "show",
		"func_name": function,
		"param":     parameters,
	})
	request, err := http.NewRequest(http.MethodPost, c.baseURL+"/Action/call", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", "iKuaiView")
	response, err := c.httpClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	var envelope callEnvelope
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, fmt.Errorf("decode %s response: %w", function, err)
	}
	switch envelope.Code {
	case 1008:
		return nil, ErrSessionExpired
	case 1003:
		return nil, ErrNoPermission
	case 0:
		// iKuai success.
	default:
		if envelope.Code != 0 && envelope.Message != "" {
			return nil, fmt.Errorf("iKuai %s failed (%d): %s", function, envelope.Code, envelope.Message)
		}
	}
	if len(envelope.Results) == 0 || string(envelope.Results) == "null" {
		return map[string]any{}, nil
	}
	var decoded any
	if err := json.Unmarshal(envelope.Results, &decoded); err != nil {
		return nil, fmt.Errorf("decode %s results: %w", function, err)
	}
	return decoded, nil
}
