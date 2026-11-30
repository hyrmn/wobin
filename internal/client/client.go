package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Client talks to a Wo Bin server's /api/v1 using a personal access token.
type Client struct {
	BaseURL string // e.g. "https://wobin.example.com" (no trailing slash)
	Token   string // full PAT secret, "wob_…"
	HTTP    *http.Client
}

// New builds a Client with a default http.Client.
func New(baseURL, token string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Token:   token,
		HTTP:    http.DefaultClient,
	}
}

// APIError is a structured error from the API's error envelope.
type APIError struct {
	Code    string
	Message string
	Status  int
}

func (e *APIError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (c *Client) do(method, path, contentType string, body io.Reader, out any) error {
	req, err := http.NewRequest(method, c.BaseURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()

	if res.StatusCode >= 400 {
		var env struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.NewDecoder(res.Body).Decode(&env); err == nil && env.Error.Code != "" {
			return &APIError{Code: env.Error.Code, Message: env.Error.Message, Status: res.StatusCode}
		}
		return &APIError{Code: "http", Message: res.Status, Status: res.StatusCode}
	}
	if out != nil {
		if err := json.NewDecoder(res.Body).Decode(out); err != nil && err != io.EOF {
			return fmt.Errorf("decode response: %w", err)
		}
	}
	return nil
}

// Whoami checks the token and returns the account behind it.
func (c *Client) Whoami() (*UserView, error) {
	var u UserView
	if err := c.do(http.MethodGet, "/api/v1/me", "", nil, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

// Set upserts one day (overwrite on repeat).
func (c *Client) Set(date string, status Status) error {
	body, err := json.Marshal(map[string]string{"status": string(status)})
	if err != nil {
		return err
	}
	return c.do(http.MethodPut, "/api/v1/days/"+date, "application/json", bytes.NewReader(body), nil)
}

// Delete clears one day (idempotent).
func (c *Client) Delete(date string) error {
	return c.do(http.MethodDelete, "/api/v1/days/"+date, "", nil, nil)
}

// List returns all entries in [from, to] (ISO dates, inclusive).
func (c *Client) List(from, to string) ([]Day, error) {
	var res struct {
		Days []Day `json:"days"`
	}
	path := fmt.Sprintf("/api/v1/days?from=%s&to=%s", from, to)
	if err := c.do(http.MethodGet, path, "", nil, &res); err != nil {
		return nil, err
	}
	return res.Days, nil
}

// Bulk applies explicit days and/or ranges atomically.
func (c *Client) Bulk(req BulkRequest) (*BulkResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	var res BulkResponse
	if err := c.do(http.MethodPost, "/api/v1/days/bulk", "application/json", bytes.NewReader(body), &res); err != nil {
		return nil, err
	}
	return &res, nil
}
