// Package arr talks to Sonarr and Radarr through their v3 HTTP APIs.
//
// The API key is sent only as the X-Api-Key header to the configured
// address. It is never logged, and errors never carry upstream text.
package arr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Error is a failure with a stable code for clients.
type Error struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
	Status    int    `json:"status"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func Invalid(msg string) *Error {
	return &Error{Code: "invalid_request", Message: msg, Status: http.StatusBadRequest}
}

// Large libraries are returned in one response by both programs.
const maxBody = 128 << 20

// Client is one configured Sonarr or Radarr.
type Client struct {
	Name string // "Sonarr" or "Radarr"
	base string
	key  string
	http *http.Client
}

// NewClient accepts the address of the web page, with an optional URL base.
func NewClient(name, address, key string) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(address), "/"))
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New(name + " URL must be http(s)://host[:port][/base]")
	}
	if key == "" {
		return nil, errors.New(name + " API key is missing")
	}
	return &Client{Name: name, base: u.String() + "/api/v3", key: key, http: &http.Client{
		Timeout: 30 * time.Second,
		// A redirect could carry the key elsewhere, and usually means a wrong address.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (c *Client) do(ctx context.Context, method, path string, query url.Values, body, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	target := c.base + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return err
	}
	req.Header.Set("X-Api-Key", c.key)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return &Error{Code: "upstream_unreachable", Message: c.Name + " did not answer.", Retryable: true, Status: http.StatusBadGateway}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil || len(raw) > maxBody {
		return &Error{Code: "upstream_error", Message: c.Name + " sent an unreadable response.", Retryable: true, Status: http.StatusBadGateway}
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return &Error{Code: "upstream_unauthorized", Message: c.Name + " rejected the API key.", Status: http.StatusBadGateway}
	case resp.StatusCode == http.StatusNotFound:
		return &Error{Code: "not_found", Message: "Not found in " + c.Name + ".", Status: http.StatusNotFound}
	case resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusConflict:
		return &Error{Code: "upstream_rejected", Message: c.Name + " rejected the request: " + validation(raw), Status: http.StatusUnprocessableEntity}
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		return &Error{Code: "upstream_error", Message: c.Name + " failed.", Retryable: true, Status: http.StatusBadGateway}
	}
	if out != nil && json.Unmarshal(raw, out) != nil {
		return &Error{Code: "upstream_error", Message: c.Name + " sent an unexpected response. Is the address correct?", Status: http.StatusBadGateway}
	}
	return nil
}

// validation returns only the names of the rejected properties: messages may
// quote paths or addresses of the server.
func validation(raw []byte) string {
	var list []struct {
		Property string `json:"propertyName"`
		Code     string `json:"errorCode"`
	}
	_ = json.Unmarshal(raw, &list)
	parts := []string{}
	for _, v := range list {
		if v.Code == "SeriesExistsValidator" || v.Code == "MovieExistsValidator" {
			return "it is already in the library."
		}
		if v.Property != "" && len(v.Property) < 64 {
			parts = append(parts, v.Property)
		}
	}
	if len(parts) == 0 {
		return "invalid values."
	}
	return "check " + strings.Join(parts, ", ") + "."
}
