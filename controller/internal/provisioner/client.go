package provisioner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

const (
	StateProvisioning = "PROVISIONING"
	StateReady        = "READY"
	StateFailed       = "FAILED"
)

type Database struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Engine   string `json:"engine"`
	SizeGB   int    `json:"sizeGB"`
	State    string `json:"state"`
	Endpoint string `json:"endpoint,omitempty"`
}

var (
	ErrNotFound       = errors.New("database not found")     // 404
	ErrRejected       = errors.New("request rejected")       // 400: nothing was created
	ErrUnavailable    = errors.New("service unavailable")    // 503: rejected before processing, safe to retry
	ErrOutcomeUnknown = errors.New("create outcome unknown") // anything else on POST: it may have been created
)

type Client struct {
	baseURL string
	http    *http.Client
}

func New(baseURL string) *Client {
	return &Client{baseURL: baseURL, http: &http.Client{Timeout: 10 * time.Second}}
}

// Create is NOT idempotent on the API side, so the caller must look at the
// error class: ErrRejected and ErrUnavailable mean "definitely not created",
// ErrOutcomeUnknown means "maybe created, we lost the id".
func (c *Client) Create(ctx context.Context, name, engine string, sizeGB int) (*Database, error) {
	body, err := json.Marshal(map[string]any{"name": name, "engine": engine, "sizeGB": sizeGB})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/databases", bytes.NewReader(body))
	if err != nil {
		return nil, err // request was never sent
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		// timeout, reset, EOF: we do not know whether the server processed it
		return nil, fmt.Errorf("%w: %v", ErrOutcomeUnknown, err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusCreated:
		var db Database
		if err := json.NewDecoder(resp.Body).Decode(&db); err != nil || db.ID == "" {
			return nil, fmt.Errorf("%w: unreadable 201 body", ErrOutcomeUnknown)
		}
		return &db, nil
	case http.StatusBadRequest:
		return nil, ErrRejected
	case http.StatusServiceUnavailable:
		return nil, ErrUnavailable
	default:
		// includes the 500 the API returns when it "loses" the response
		return nil, fmt.Errorf("%w: status %d", ErrOutcomeUnknown, resp.StatusCode)
	}
}

// Get and Delete are safe to repeat, so any failure is just an error to retry.
func (c *Client) Get(ctx context.Context, id string) (*Database, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/databases/"+id, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		var db Database
		if err := json.NewDecoder(resp.Body).Decode(&db); err != nil {
			return nil, err
		}
		return &db, nil
	case http.StatusNotFound:
		return nil, ErrNotFound
	default:
		return nil, fmt.Errorf("get %s: unexpected status %d", id, resp.StatusCode)
	}
}

func (c *Client) Delete(ctx context.Context, id string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.baseURL+"/databases/"+id, nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusNoContent:
		return nil
	case http.StatusNotFound:
		return ErrNotFound // caller treats this as success: already gone
	default:
		return fmt.Errorf("delete %s: unexpected status %d", id, resp.StatusCode)
	}
}
