// Package github signs the user in to GitHub and calls its API for them.
package github

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Set when building, never at run time, so nothing on the user's computer can
// quietly send their sign-in somewhere else.
var (
	// clientID names the app that is registered with GitHub. It is public. There is
	// no client secret, because the device flow does not need one.
	clientID = "Ov23liq769Use9tR3SmN"
	webURL   = "https://github.com"
	apiURL   = "https://api.github.com"
	// Files go to an address of their own.
	uploadURL = "https://uploads.github.com"
)

// repo covers code, pull requests and notifications. read:org is for team review
// requests. offline_access asks for tokens that expire and can be renewed.
const scopes = "repo workflow read:org offline_access"

const (
	renewEarly  = 5 * time.Minute
	maxResponse = 16 << 20
)

var (
	ErrSignedOut     = errors.New("Sign in to GitHub first.")
	ErrNoAccess      = errors.New("GitHub can't find this, or your account doesn't have access to it.")
	ErrNotRegistered = errors.New("This build of Slipstream isn't registered with GitHub yet, so it can't sign in.")
)

type User struct {
	Login     string `json:"login"`
	Name      string `json:"name"`
	AvatarURL string `json:"avatar_url"`
}

// Credentials are what the system's secure storage holds. The profile is kept with
// them so the app can show who is signed in while offline.
type Credentials struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	Expires      time.Time `json:"expires,omitzero"` // zero when the token does not expire
	User         User      `json:"user"`
}

// Store keeps credentials between runs. Load returns nil when there are none.
type Store interface {
	Load() (*Credentials, error)
	Save(*Credentials) error
	Delete() error
}

type Client struct {
	ClientID  string
	WebURL    string
	APIURL    string
	UploadURL string
	Store     Store
	HTTP      *http.Client

	now  func() time.Time
	wait func(context.Context, time.Duration) error

	// mu also stops two requests from renewing at once: a refresh token only works once.
	mu     sync.Mutex
	loaded bool
	creds  *Credentials
}

func New(store Store) *Client {
	return &Client{
		ClientID: clientID, WebURL: webURL, APIURL: apiURL, UploadURL: uploadURL, Store: store,
		HTTP: &http.Client{Timeout: 30 * time.Second},
		now:  time.Now, wait: sleep,
	}
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// load reads the store once. The caller must hold mu.
func (c *Client) load() error {
	if c.loaded {
		return nil
	}
	creds, err := c.Store.Load()
	if err != nil {
		return fmt.Errorf("Your saved GitHub sign-in could not be read: %w", err)
	}
	c.creds, c.loaded = creds, true
	return nil
}

// CurrentUser is who is signed in, or nil. It does not use the network.
func (c *Client) CurrentUser() (*User, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.load(); err != nil || c.creds == nil {
		return nil, err
	}
	user := c.creds.User
	return &user, nil
}

// SignOut forgets the credentials on this computer.
func (c *Client) SignOut() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.Store.Delete(); err != nil {
		return fmt.Errorf("Your GitHub sign-in could not be removed: %w", err)
	}
	c.creds, c.loaded = nil, true
	return nil
}

// Token is a working access token, or nothing if nobody is signed in.
func (c *Client) Token(ctx context.Context) string {
	token, err := c.token(ctx, "")
	if err != nil {
		return ""
	}
	return token
}

// token returns a working access token, renewing it if it is about to expire.
// Pass a token GitHub has just rejected as bad to force a renewal.
func (c *Client) token(ctx context.Context, bad string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.load(); err != nil {
		return "", err
	}
	if c.creds == nil {
		return "", ErrSignedOut
	}
	expiring := !c.creds.Expires.IsZero() && c.now().Add(renewEarly).After(c.creds.Expires)
	if !expiring && c.creds.AccessToken != bad {
		return c.creds.AccessToken, nil
	}
	if err := c.renew(ctx); err != nil {
		return "", err
	}
	return c.creds.AccessToken, nil
}

// renew swaps the refresh token for a new pair. The caller must hold mu.
func (c *Client) renew(ctx context.Context) error {
	// Another copy of the app may have renewed already, which would have used up our refresh token.
	if saved, err := c.Store.Load(); err == nil && saved != nil && saved.AccessToken != c.creds.AccessToken {
		c.creds = saved
		if saved.Expires.IsZero() || c.now().Add(renewEarly).Before(saved.Expires) {
			return nil
		}
	}
	if c.creds.RefreshToken == "" {
		return c.expire()
	}
	reply, err := c.requestToken(ctx, url.Values{
		"client_id": {c.ClientID}, "grant_type": {"refresh_token"}, "refresh_token": {c.creds.RefreshToken},
	})
	if err != nil {
		return err // probably offline, so stay signed in and try again later
	}
	if reply.Error == "bad_refresh_token" {
		return c.expire()
	}
	if reply.Error != "" {
		return reply.err()
	}
	next := c.credentials(reply)
	next.User = c.creds.User
	c.creds = next
	if err := c.Store.Save(next); err != nil {
		return fmt.Errorf("Your renewed GitHub sign-in could not be saved: %w", err)
	}
	return nil
}

func (c *Client) expire() error {
	c.creds = nil
	if err := c.Store.Delete(); err != nil {
		return fmt.Errorf("Your old GitHub sign-in could not be removed: %w", err)
	}
	return errors.New("Your GitHub sign-in has expired. Sign in again.")
}

// Get fetches an API path, such as "/user", into out.
func (c *Client) Get(ctx context.Context, path string, out any) error {
	return c.call(ctx, http.MethodGet, path, nil, out)
}

// query runs a GraphQL query. GitHub can answer part of one and refuse the rest,
// so out may be filled in even when there is an error.
func (c *Client) query(ctx context.Context, text string, vars map[string]any, out any) error {
	body, err := json.Marshal(map[string]any{"query": text, "variables": vars})
	if err != nil {
		return err
	}
	reply := struct {
		Data   any
		Errors []struct{ Type, Message string }
	}{Data: out}
	if err := c.call(ctx, http.MethodPost, "/graphql", body, &reply); err != nil {
		return err
	}
	if len(reply.Errors) == 0 {
		return nil
	}
	if reply.Errors[0].Type == "NOT_FOUND" {
		return ErrNoAccess
	}
	return errors.New("GitHub refused the request: " + reply.Errors[0].Message)
}

func (c *Client) call(ctx context.Context, method, path string, body []byte, out any) error {
	token, err := c.token(ctx, "")
	if err != nil {
		return err
	}
	status, err := c.request(ctx, method, token, path, body, out)
	if status != http.StatusUnauthorized {
		return err
	}
	if token, err = c.token(ctx, token); err != nil {
		return err
	}
	_, err = c.request(ctx, method, token, path, body, out)
	return err
}

func (c *Client) request(ctx context.Context, method, token, path string, body []byte, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.APIURL+path, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	accept := "application/vnd.github+json"
	if strings.Contains(path, "/releases") {
		accept = "application/vnd.github.full+json" // with the notes as HTML too
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	return c.send(req, out)
}

// reasons gives the specific problems GitHub lists, which come as text or as objects.
func reasons(list []json.RawMessage) string {
	var out []string
	for _, raw := range list {
		var text string
		var object struct{ Message string }
		if json.Unmarshal(raw, &text) != nil && json.Unmarshal(raw, &object) == nil {
			text = object.Message
		}
		if text != "" {
			out = append(out, text)
		}
	}
	return strings.Join(out, ". ")
}

func (c *Client) send(req *http.Request, out any) (int, error) {
	req.Header.Set("User-Agent", "Slipstream")
	res, err := c.HTTP.Do(req)
	if err != nil {
		if req.Context().Err() != nil {
			return 0, req.Context().Err()
		}
		return 0, errors.New("GitHub could not be reached. Check your internet connection.")
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxResponse))
	if err != nil {
		return res.StatusCode, errors.New("The connection to GitHub was interrupted.")
	}
	if res.StatusCode >= 300 {
		var problem struct {
			Message, Error string
			Errors         []json.RawMessage
		}
		_ = json.Unmarshal(body, &problem)
		if problem.Error != "" && res.StatusCode < 500 && out != nil {
			// The sign-in pages explain what went wrong in the reply itself.
			return res.StatusCode, json.Unmarshal(body, out)
		}
		if problem.Message == "" {
			problem.Message = strings.ToLower(http.StatusText(res.StatusCode))
		}
		return res.StatusCode, fmt.Errorf("GitHub refused the request (%d): %s", res.StatusCode, cmp.Or(reasons(problem.Errors), problem.Message))
	}
	if out == nil {
		return res.StatusCode, nil // the caller only needs to know that it worked
	}
	if err := json.Unmarshal(body, out); err != nil {
		return res.StatusCode, errors.New("GitHub sent a reply that Slipstream could not read.")
	}
	return res.StatusCode, nil
}
