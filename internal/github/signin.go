package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DeviceCode is a sign-in in progress. The user types UserCode in at URL.
type DeviceCode struct {
	UserCode   string
	URL        string
	deviceCode string
	interval   time.Duration
	expires    time.Time
}

type tokenReply struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	Interval     int    `json:"interval"`
	Error        string `json:"error"`
	Description  string `json:"error_description"`
}

func (r *tokenReply) err() error {
	switch r.Error {
	case "expired_token":
		return errors.New("That code has expired. Try again to get a new one.")
	case "access_denied":
		return errors.New("The sign-in was cancelled on GitHub.")
	case "device_flow_disabled":
		return errors.New("Device sign-in is turned off for this app. Turn on “Enable Device Flow” in its settings on GitHub.")
	case "incorrect_client_credentials", "Not Found":
		return errors.New("GitHub does not recognise this app's client ID.")
	}
	if r.Description != "" {
		return fmt.Errorf("GitHub refused the sign-in: %s", r.Description)
	}
	return fmt.Errorf("GitHub refused the sign-in: %s", r.Error)
}

func (c *Client) post(ctx context.Context, path string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.WebURL+path, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	_, err = c.send(req, out)
	return err
}

func (c *Client) requestToken(ctx context.Context, form url.Values) (*tokenReply, error) {
	var reply tokenReply
	if err := c.post(ctx, "/login/oauth/access_token", form, &reply); err != nil {
		return nil, err
	}
	if reply.Error == "" && reply.AccessToken == "" {
		return nil, errors.New("GitHub sent a reply that Slipstream could not read.")
	}
	return &reply, nil
}

func (c *Client) credentials(r *tokenReply) *Credentials {
	creds := &Credentials{AccessToken: r.AccessToken, RefreshToken: r.RefreshToken}
	if r.ExpiresIn > 0 {
		creds.Expires = c.now().Add(time.Duration(r.ExpiresIn) * time.Second)
	}
	return creds
}

// StartSignIn asks GitHub for a code to show the user.
func (c *Client) StartSignIn(ctx context.Context) (*DeviceCode, error) {
	if c.ClientID == "" {
		return nil, ErrNotRegistered
	}
	var reply struct {
		tokenReply
		DeviceCode string `json:"device_code"`
		UserCode   string `json:"user_code"`
		URL        string `json:"verification_uri"`
	}
	form := url.Values{"client_id": {c.ClientID}, "scope": {scopes}}
	if err := c.post(ctx, "/login/device/code", form, &reply); err != nil {
		return nil, err
	}
	if reply.Error != "" {
		return nil, reply.err()
	}
	// This address is opened in the user's browser, so it has to be GitHub's own.
	if reply.DeviceCode == "" || reply.UserCode == "" || !strings.HasPrefix(reply.URL, c.WebURL+"/") {
		return nil, errors.New("GitHub sent a reply that Slipstream could not read.")
	}
	return &DeviceCode{
		UserCode: reply.UserCode, URL: reply.URL, deviceCode: reply.DeviceCode,
		interval: time.Duration(max(reply.Interval, 5)) * time.Second,
		expires:  c.now().Add(time.Duration(reply.ExpiresIn) * time.Second),
	}, nil
}

// FinishSignIn waits for the user to enter the code, then saves the sign-in.
func (c *Client) FinishSignIn(ctx context.Context, code *DeviceCode) (*User, error) {
	interval := code.interval
	for {
		if err := c.wait(ctx, interval); err != nil {
			return nil, err
		}
		if c.now().After(code.expires) {
			return nil, (&tokenReply{Error: "expired_token"}).err()
		}
		reply, err := c.requestToken(ctx, url.Values{
			"client_id": {c.ClientID}, "device_code": {code.deviceCode},
			"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"},
		})
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			continue // a dropped connection should not end the sign-in; the code's expiry will
		}
		switch reply.Error {
		case "":
			return c.accept(ctx, c.credentials(reply))
		case "authorization_pending":
		case "slow_down":
			interval = max(interval+5*time.Second, time.Duration(reply.Interval)*time.Second)
		default:
			return nil, reply.err()
		}
	}
}

func (c *Client) accept(ctx context.Context, creds *Credentials) (*User, error) {
	if _, err := c.request(ctx, http.MethodGet, creds.AccessToken, "/user", nil, &creds.User); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// The user may have cancelled while the profile was loading.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := c.Store.Save(creds); err != nil {
		return nil, fmt.Errorf("Your sign-in worked but could not be saved: %w", err)
	}
	c.creds, c.loaded = creds, true
	user := creds.User
	return &user, nil
}
