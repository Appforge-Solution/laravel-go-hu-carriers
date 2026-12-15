// Package mpl provides Magyar Posta shipment, manifest and tracking operations.
package mpl

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Appforge-Solution/laravel-go-hu-carriers/internal/wire"
	"github.com/Appforge-Solution/laravel-go-hu-carriers/parcel"
)

// Config sets MPL credentials, accounting details, label format and endpoints.
type Config struct {
	ClientID, ClientSecret, APIKey, AccountingCode string
	Agreement, AccountNumber, WebshopID, LabelType string
	Sandbox                                        bool
	BaseURL, FeedURL                               string
	HTTPClient                                     *http.Client
}

// Client caches OAuth credentials per account and is safe for concurrent calls.
type Client struct {
	cfg        Config
	api        wire.API
	mu         sync.Mutex
	token      string
	expiry     time.Time
	refreshing chan struct{}
}

var _ parcel.Carrier = (*Client)(nil)

// New creates an MPL client with its own token cache and an A6 default label size.
func New(cfg Config) *Client {
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://core.api.posta.hu"
		if cfg.Sandbox {
			cfg.BaseURL = "https://sandbox.api.posta.hu"
		}
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	cfg.FeedURL = cmp.Or(cfg.FeedURL, "https://httpmegosztas.posta.hu/PartnerExtra/Out")
	cfg.Agreement = cmp.Or(cfg.Agreement, cfg.AccountingCode)
	cfg.LabelType = cmp.Or(cfg.LabelType, "A6")
	return &Client{cfg: cfg, api: wire.New("mpl", cfg.HTTPClient)}
}

func (c *Client) fetchToken(ctx context.Context) (string, time.Time, error) {
	start := time.Now()
	headers := http.Header{
		"Content-Type":  {"application/x-www-form-urlencoded"},
		"Authorization": {"Basic " + base64.StdEncoding.EncodeToString([]byte(c.cfg.ClientID+":"+c.cfg.ClientSecret))},
	}
	data, err := c.api.Do(ctx, "OAuth", http.MethodPost, c.cfg.BaseURL+"/oauth2/token", []byte("grant_type=client_credentials"), headers)
	if err != nil {
		return "", time.Time{}, err
	}
	var res struct {
		Token string    `json:"access_token"`
		TTL   wire.Text `json:"expires_in"`
	}
	if json.Unmarshal(data, &res) != nil || res.Token == "" {
		return "", time.Time{}, c.api.Invalid("OAuth")
	}
	ttl, err := strconv.ParseInt(string(res.TTL), 10, 32)
	if err != nil || ttl <= 0 {
		return "", time.Time{}, c.api.Invalid("OAuth")
	}
	lifetime := time.Duration(ttl) * time.Second
	return res.Token, start.Add(lifetime - min(time.Minute, lifetime/10)), nil
}

func (c *Client) accessToken(ctx context.Context) (string, error) {
	for {
		c.mu.Lock()
		if time.Now().Before(c.expiry) {
			token := c.token
			c.mu.Unlock()
			return token, nil
		}
		if wait := c.refreshing; wait != nil {
			c.mu.Unlock()
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		c.refreshing = make(chan struct{})
		c.mu.Unlock()

		token, expiry, err := c.fetchToken(ctx)
		c.mu.Lock()
		c.token, c.expiry = token, expiry
		close(c.refreshing)
		c.refreshing = nil
		c.mu.Unlock()
		return token, err
	}
}

func requestID() string {
	var id [16]byte
	rand.Read(id[:])
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
}

func (c *Client) call(ctx context.Context, op, method, path string, payload any) ([]byte, error) {
	if c.cfg.ClientID == "" || c.cfg.ClientSecret == "" || c.cfg.AccountingCode == "" {
		return nil, parcel.ErrConfiguration
	}
	token, err := c.accessToken(ctx)
	if err != nil {
		return nil, err
	}
	headers := http.Header{
		"Authorization":     {"Bearer " + token},
		"X-Accounting-Code": {c.cfg.AccountingCode},
		"X-Request-ID":      {requestID()},
		"Accept":            {"application/json"},
	}
	if c.cfg.APIKey != "" {
		headers.Set("X-API-Key", c.cfg.APIKey)
	}
	var body []byte
	if payload != nil {
		body, err = json.Marshal(payload)
		if err != nil {
			return nil, parcel.ErrInvalidRequest
		}
		headers.Set("Content-Type", "application/json")
	}
	data, err := c.api.Do(ctx, op, method, c.cfg.BaseURL+path, body, headers)
	var failure *parcel.Error
	if errors.As(err, &failure) && failure.HTTPStatus == http.StatusUnauthorized {
		// Refresh on the next call without replaying a potentially successful write.
		c.mu.Lock()
		if c.token == token {
			c.expiry = time.Time{}
		}
		c.mu.Unlock()
	}
	return data, err
}
