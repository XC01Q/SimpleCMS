package cfapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultBaseURL   = "https://api.cloudflare.com/client/v4"
	maxResponseBytes = 2 * 1024 * 1024
	maxRetries       = 2
)

// APIError represents a sanitized error returned by Cloudflare API v4.
type APIError struct {
	StatusCode int
	Codes      []int
	Message    string
}

func (e *APIError) Error() string {
	if len(e.Codes) > 0 {
		return fmt.Sprintf("cloudflare api error (status=%d codes=%v): %s", e.StatusCode, e.Codes, e.Message)
	}
	return fmt.Sprintf("cloudflare api error (status=%d): %s", e.StatusCode, e.Message)
}

type cfEnvelope struct {
	Success bool            `json:"success"`
	Errors  []cfErrorDetail `json:"errors"`
	Result  json.RawMessage `json:"result"`
}

type cfErrorDetail struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// TokenInfo represents /user/tokens/verify result.
type TokenInfo struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	NotBefore string `json:"not_before,omitempty"`
	ExpiresOn string `json:"expires_on,omitempty"`
}

// Zone represents a Cloudflare DNS zone.
type Zone struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Account struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"account"`
}

// Capabilities reports read-probe results for required token scopes.
type Capabilities struct {
	ZoneRead     bool
	DNSRead      bool
	SettingsRead bool
	TunnelRead   bool
	Turnstile    bool
	OriginCA     bool
	WAF          bool
	Missing      []string
}

// DNSRecord represents a Cloudflare DNS record.
type DNSRecord struct {
	ID      string `json:"id,omitempty"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Proxied *bool  `json:"proxied,omitempty"`
	TTL     int    `json:"ttl,omitempty"`
}

// ZoneSetting represents a Cloudflare zone setting value.
type ZoneSetting struct {
	ID    string          `json:"id"`
	Value json.RawMessage `json:"value"`
}

// Tunnel represents a Cloudflare Tunnel (cfd_tunnel).
type Tunnel struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Token  string `json:"token,omitempty"`
}

// TunnelIngressRule defines a single ingress route in tunnel configuration.
type TunnelIngressRule struct {
	Hostname string `json:"hostname,omitempty"`
	Service  string `json:"service"`
}

// TurnstileWidget represents a Cloudflare Turnstile widget.
type TurnstileWidget struct {
	SiteKey string   `json:"sitekey"`
	Secret  string   `json:"secret,omitempty"`
	Name    string   `json:"name"`
	Domains []string `json:"domains"`
	Mode    string   `json:"mode"`
}

// OriginCertRequest represents POST /certificates request payload.
type OriginCertRequest struct {
	CSR               string   `json:"csr"`
	Hostnames         []string `json:"hostnames"`
	RequestType       string   `json:"request_type"`
	RequestedValidity int      `json:"requested_validity"`
}

// OriginCertResponse represents POST /certificates result.
type OriginCertResponse struct {
	ID          string   `json:"id"`
	Certificate string   `json:"certificate"`
	Hostnames   []string `json:"hostnames"`
	ExpiresOn   string   `json:"expires_on"`
}

// WAFRule represents a rule inside a Cloudflare custom ruleset.
type WAFRule struct {
	ID          string `json:"id,omitempty"`
	Expression  string `json:"expression"`
	Action      string `json:"action"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
}

// WAFRuleset represents a zone phase ruleset.
type WAFRuleset struct {
	ID          string    `json:"id,omitempty"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	Kind        string    `json:"kind"`
	Phase       string    `json:"phase"`
	Rules       []WAFRule `json:"rules"`
}

// Client defines Cloudflare API operations required by Plan and Apply workflows.
type Client interface {
	VerifyToken(ctx context.Context) (*TokenInfo, error)
	FindZoneByDomain(ctx context.Context, domain string) (*Zone, error)
	ProbeCapabilities(ctx context.Context, accountID, zoneID string) (*Capabilities, error)
	ListDNSRecords(ctx context.Context, zoneID string) ([]DNSRecord, error)
	UpsertDNSRecord(ctx context.Context, zoneID string, rec DNSRecord) (*DNSRecord, bool, error)
	GetZoneSetting(ctx context.Context, zoneID, settingID string) (*ZoneSetting, error)
	PatchZoneSetting(ctx context.Context, zoneID, settingID string, value any) error
	ListTunnels(ctx context.Context, accountID, name string) ([]Tunnel, error)
	CreateTunnel(ctx context.Context, accountID, name string) (*Tunnel, error)
	PutTunnelConfig(ctx context.Context, accountID, tunnelID string, rules []TunnelIngressRule) error
	GetTunnelToken(ctx context.Context, accountID, tunnelID string) (string, error)
	ListTurnstileWidgets(ctx context.Context, accountID string) ([]TurnstileWidget, error)
	CreateTurnstileWidget(ctx context.Context, accountID, name string, domains []string, mode string) (*TurnstileWidget, error)
	CreateOriginCertificate(ctx context.Context, req OriginCertRequest) (*OriginCertResponse, error)
	GetWAFRuleset(ctx context.Context, zoneID string) (*WAFRuleset, error)
	PutWAFRuleset(ctx context.Context, zoneID string, rules []WAFRule) (*WAFRuleset, error)
}

// HTTPClient is a hardened Cloudflare API v4 HTTP client with strict host allowlisting,
// redirect blocking, token redaction, and safe retries on idempotent requests.
type HTTPClient struct {
	token       string
	baseURL     string
	allowedHost string
	httpClient  *http.Client
	retryDelay  time.Duration
}

// NewHTTPClient creates a Cloudflare API v4 HTTPClient pinned to api.cloudflare.com.
func NewHTTPClient(apiToken string) *HTTPClient {
	return &HTTPClient{
		token:       strings.TrimSpace(apiToken),
		baseURL:     defaultBaseURL,
		allowedHost: "api.cloudflare.com",
		retryDelay:  250 * time.Millisecond,
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// NewHTTPClientForTest creates an HTTPClient pointed at a test httptest.Server URL.
func NewHTTPClientForTest(apiToken, baseURL string) (*HTTPClient, error) {
	u, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("invalid test base URL %q", baseURL)
	}
	c := NewHTTPClient(apiToken)
	c.baseURL = strings.TrimRight(baseURL, "/")
	c.allowedHost = strings.ToLower(u.Host)
	c.retryDelay = 10 * time.Millisecond
	return c, nil
}

func (c *HTTPClient) redact(s string) string {
	if c.token == "" {
		return s
	}
	return strings.ReplaceAll(s, c.token, "[REDACTED]")
}

func (c *HTTPClient) doJSON(ctx context.Context, method, path string, body any, out any) error {
	if c.token == "" {
		return errors.New("cloudflare API token is empty")
	}

	fullURL := c.baseURL + path
	parsed, err := url.Parse(fullURL)
	if err != nil || !strings.EqualFold(parsed.Host, c.allowedHost) {
		return fmt.Errorf("disallowed cloudflare API host")
	}

	var payloadBytes []byte
	if body != nil {
		payloadBytes, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}

	idempotent := method == http.MethodGet || method == http.MethodPut
	attempts := 1
	if idempotent {
		attempts = 1 + maxRetries
	}

	var lastErr error
	retryDelay := c.retryDelay
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			wait := retryDelay * time.Duration(1<<(attempt-1))
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
			}
		}

		var bodyReader io.Reader
		if payloadBytes != nil {
			bodyReader = bytes.NewReader(payloadBytes)
		}
		req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
		if err != nil {
			return errors.New(c.redact(err.Error()))
		}
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "Mozilla/5.0")

		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = errors.New(c.redact(err.Error()))
			continue
		}

		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = errors.New(c.redact(readErr.Error()))
			continue
		}

		if (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500) && idempotent && attempt+1 < attempts {
			if ra := strings.TrimSpace(resp.Header.Get("Retry-After")); ra != "" {
				if sec, convErr := strconv.Atoi(ra); convErr == nil && sec > 0 && sec <= 3 {
					retryDelay = time.Duration(sec) * time.Second
				}
			}
			lastErr = &APIError{StatusCode: resp.StatusCode, Message: "transient upstream error"}
			continue
		}

		var env cfEnvelope
		if decErr := json.Unmarshal(raw, &env); decErr != nil {
			return &APIError{StatusCode: resp.StatusCode, Message: fmt.Sprintf("invalid json response (status=%d)", resp.StatusCode)}
		}
		if !env.Success || resp.StatusCode >= 400 {
			codes := make([]int, 0, len(env.Errors))
			msgs := make([]string, 0, len(env.Errors))
			for _, e := range env.Errors {
				codes = append(codes, e.Code)
				msgs = append(msgs, c.redact(e.Message))
			}
			msg := strings.Join(msgs, "; ")
			if msg == "" {
				msg = http.StatusText(resp.StatusCode)
			}
			return &APIError{
				StatusCode: resp.StatusCode,
				Codes:      codes,
				Message:    msg,
			}
		}

		if out != nil && len(env.Result) > 0 && string(env.Result) != "null" {
			if err := json.Unmarshal(env.Result, out); err != nil {
				return fmt.Errorf("decode cloudflare result: %w", err)
			}
		}
		return nil
	}

	return lastErr
}

func (c *HTTPClient) VerifyToken(ctx context.Context) (*TokenInfo, error) {
	var info TokenInfo
	if err := c.doJSON(ctx, http.MethodGet, "/user/tokens/verify", nil, &info); err != nil {
		return nil, err
	}
	return &info, nil
}

func (c *HTTPClient) FindZoneByDomain(ctx context.Context, rawDomain string) (*Zone, error) {
	host := normalizeDomainHost(rawDomain)
	if host == "" {
		return nil, fmt.Errorf("site domain is empty")
	}

	parts := strings.Split(host, ".")
	for i := 0; i <= len(parts)-2; i++ {
		candidate := strings.Join(parts[i:], ".")
		var zones []Zone
		q := url.Values{}
		q.Set("name", candidate)
		q.Set("per_page", "5")
		if err := c.doJSON(ctx, http.MethodGet, "/zones?"+q.Encode(), nil, &zones); err != nil {
			return nil, err
		}
		if len(zones) > 0 {
			return &zones[0], nil
		}
	}
	return nil, fmt.Errorf("zone not found for domain %q", host)
}

func (c *HTTPClient) ProbeCapabilities(ctx context.Context, accountID, zoneID string) (*Capabilities, error) {
	caps := &Capabilities{}

	if zoneID != "" {
		if err := c.doJSON(ctx, http.MethodGet, "/zones/"+url.PathEscape(zoneID), nil, nil); err == nil {
			caps.ZoneRead = true
		} else {
			caps.Missing = append(caps.Missing, "Zone -> Zone: Read")
		}

		if err := c.doJSON(ctx, http.MethodGet, "/zones/"+url.PathEscape(zoneID)+"/dns_records?per_page=1", nil, nil); err == nil {
			caps.DNSRead = true
		} else {
			caps.Missing = append(caps.Missing, "Zone -> DNS: Edit")
		}

		if err := c.doJSON(ctx, http.MethodGet, "/zones/"+url.PathEscape(zoneID)+"/settings/ssl", nil, nil); err == nil {
			caps.SettingsRead = true
		} else {
			caps.Missing = append(caps.Missing, "Zone -> Zone Settings: Edit")
		}

		if err := c.doJSON(ctx, http.MethodGet, "/certificates?zone_id="+url.QueryEscape(zoneID), nil, nil); err == nil {
			caps.OriginCA = true
		} else {
			caps.Missing = append(caps.Missing, "Zone -> SSL and Certificates: Edit (Origin CA)")
		}

		if err := c.doJSON(ctx, http.MethodGet, "/zones/"+url.PathEscape(zoneID)+"/rulesets/phases/http_request_firewall_custom/entrypoint", nil, nil); err == nil || isNotFoundAPIError(err) {
			caps.WAF = true
		} else {
			caps.Missing = append(caps.Missing, "Zone -> Zone WAF: Edit")
		}
	}

	if accountID != "" {
		if err := c.doJSON(ctx, http.MethodGet, "/accounts/"+url.PathEscape(accountID)+"/cfd_tunnel?per_page=1", nil, nil); err == nil {
			caps.TunnelRead = true
		} else {
			caps.Missing = append(caps.Missing, "Account -> Cloudflare Tunnel: Edit")
		}

		if err := c.doJSON(ctx, http.MethodGet, "/accounts/"+url.PathEscape(accountID)+"/challenges/widgets?per_page=1", nil, nil); err == nil {
			caps.Turnstile = true
		} else {
			caps.Missing = append(caps.Missing, "Account -> Turnstile: Edit")
		}
	}

	return caps, nil
}

func (c *HTTPClient) ListDNSRecords(ctx context.Context, zoneID string) ([]DNSRecord, error) {
	var records []DNSRecord
	if err := c.doJSON(ctx, http.MethodGet, "/zones/"+url.PathEscape(zoneID)+"/dns_records?per_page=100", nil, &records); err != nil {
		return nil, err
	}
	return records, nil
}

func (c *HTTPClient) UpsertDNSRecord(ctx context.Context, zoneID string, rec DNSRecord) (*DNSRecord, bool, error) {
	q := url.Values{}
	q.Set("type", rec.Type)
	q.Set("name", rec.Name)
	var existing []DNSRecord
	if err := c.doJSON(ctx, http.MethodGet, "/zones/"+url.PathEscape(zoneID)+"/dns_records?"+q.Encode(), nil, &existing); err != nil {
		return nil, false, err
	}

	if rec.TTL == 0 {
		rec.TTL = 1 // automatic
	}

	if len(existing) > 0 {
		cur := existing[0]
		sameProxied := (cur.Proxied == nil && rec.Proxied == nil) ||
			(cur.Proxied != nil && rec.Proxied != nil && *cur.Proxied == *rec.Proxied)
		if cur.Content == rec.Content && sameProxied {
			return &cur, false, nil
		}
		var updated DNSRecord
		if err := c.doJSON(ctx, http.MethodPatch, "/zones/"+url.PathEscape(zoneID)+"/dns_records/"+url.PathEscape(cur.ID), rec, &updated); err != nil {
			return nil, false, err
		}
		return &updated, true, nil
	}

	var created DNSRecord
	if err := c.doJSON(ctx, http.MethodPost, "/zones/"+url.PathEscape(zoneID)+"/dns_records", rec, &created); err != nil {
		return nil, false, err
	}
	return &created, true, nil
}

func (c *HTTPClient) GetZoneSetting(ctx context.Context, zoneID, settingID string) (*ZoneSetting, error) {
	var s ZoneSetting
	if err := c.doJSON(ctx, http.MethodGet, "/zones/"+url.PathEscape(zoneID)+"/settings/"+url.PathEscape(settingID), nil, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

func (c *HTTPClient) PatchZoneSetting(ctx context.Context, zoneID, settingID string, value any) error {
	return c.doJSON(ctx, http.MethodPatch, "/zones/"+url.PathEscape(zoneID)+"/settings/"+url.PathEscape(settingID), map[string]any{
		"value": value,
	}, nil)
}

func (c *HTTPClient) ListTunnels(ctx context.Context, accountID, name string) ([]Tunnel, error) {
	q := url.Values{}
	q.Set("is_deleted", "false")
	if name != "" {
		q.Set("name", name)
	}
	var tunnels []Tunnel
	if err := c.doJSON(ctx, http.MethodGet, "/accounts/"+url.PathEscape(accountID)+"/cfd_tunnel?"+q.Encode(), nil, &tunnels); err != nil {
		return nil, err
	}
	return tunnels, nil
}

func (c *HTTPClient) CreateTunnel(ctx context.Context, accountID, name string) (*Tunnel, error) {
	var tun Tunnel
	err := c.doJSON(ctx, http.MethodPost, "/accounts/"+url.PathEscape(accountID)+"/cfd_tunnel", map[string]any{
		"name":       name,
		"config_src": "cloudflare",
	}, &tun)
	if err != nil {
		return nil, err
	}
	return &tun, nil
}

func (c *HTTPClient) PutTunnelConfig(ctx context.Context, accountID, tunnelID string, rules []TunnelIngressRule) error {
	return c.doJSON(ctx, http.MethodPut, "/accounts/"+url.PathEscape(accountID)+"/cfd_tunnel/"+url.PathEscape(tunnelID)+"/configurations", map[string]any{
		"config": map[string]any{
			"ingress": rules,
		},
	}, nil)
}

func (c *HTTPClient) GetTunnelToken(ctx context.Context, accountID, tunnelID string) (string, error) {
	var token string
	if err := c.doJSON(ctx, http.MethodGet, "/accounts/"+url.PathEscape(accountID)+"/cfd_tunnel/"+url.PathEscape(tunnelID)+"/token", nil, &token); err != nil {
		return "", err
	}
	return token, nil
}

func (c *HTTPClient) ListTurnstileWidgets(ctx context.Context, accountID string) ([]TurnstileWidget, error) {
	var widgets []TurnstileWidget
	if err := c.doJSON(ctx, http.MethodGet, "/accounts/"+url.PathEscape(accountID)+"/challenges/widgets", nil, &widgets); err != nil {
		return nil, err
	}
	return widgets, nil
}

func (c *HTTPClient) CreateTurnstileWidget(ctx context.Context, accountID, name string, domains []string, mode string) (*TurnstileWidget, error) {
	var w TurnstileWidget
	err := c.doJSON(ctx, http.MethodPost, "/accounts/"+url.PathEscape(accountID)+"/challenges/widgets", map[string]any{
		"name":    name,
		"domains": domains,
		"mode":    mode,
	}, &w)
	if err != nil {
		return nil, err
	}
	return &w, nil
}

func (c *HTTPClient) CreateOriginCertificate(ctx context.Context, req OriginCertRequest) (*OriginCertResponse, error) {
	var resp OriginCertResponse
	if err := c.doJSON(ctx, http.MethodPost, "/certificates", req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *HTTPClient) GetWAFRuleset(ctx context.Context, zoneID string) (*WAFRuleset, error) {
	var rs WAFRuleset
	if err := c.doJSON(ctx, http.MethodGet, "/zones/"+url.PathEscape(zoneID)+"/rulesets/phases/http_request_firewall_custom/entrypoint", nil, &rs); err != nil {
		return nil, err
	}
	return &rs, nil
}

func (c *HTTPClient) PutWAFRuleset(ctx context.Context, zoneID string, rules []WAFRule) (*WAFRuleset, error) {
	var rs WAFRuleset
	err := c.doJSON(ctx, http.MethodPut, "/zones/"+url.PathEscape(zoneID)+"/rulesets/phases/http_request_firewall_custom/entrypoint", map[string]any{
		"name":        "SimpleCMS Zone Custom WAF",
		"description": "Managed by SimpleCMS",
		"kind":        "zone",
		"phase":       "http_request_firewall_custom",
		"rules":       rules,
	}, &rs)
	if err != nil {
		return nil, err
	}
	return &rs, nil
}

func isNotFoundAPIError(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound
}

func normalizeDomainHost(raw string) string {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" {
		return ""
	}
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil && u.Host != "" {
			s = u.Host
		}
	}
	if h, _, err := net.SplitHostPort(s); err == nil {
		s = h
	}
	return strings.TrimSuffix(s, ".")
}
