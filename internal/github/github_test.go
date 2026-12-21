package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zalando/go-keyring"
)

type memStore struct {
	mu    sync.Mutex
	creds *Credentials
}

func (m *memStore) Load() (*Credentials, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.creds == nil {
		return nil, nil
	}
	c := *m.creds
	return &c, nil
}
func (m *memStore) Save(c *Credentials) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	saved := *c
	m.creds = &saved
	return nil
}
func (m *memStore) Delete() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.creds = nil
	return nil
}

// fake is a small GitHub. Each poll takes the next reply in polls. Refresh tokens
// work once, like the real ones.
type fake struct {
	mu      sync.Mutex
	polls   []string
	valid   string // the access token the API accepts
	refresh string // the refresh token that still works
	renewed int
	down    bool
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		http.Error(w, "down", http.StatusBadGateway)
		return
	}
	switch r.URL.Path {
	case "/login/device/code":
		if !strings.Contains(r.FormValue("scope"), "offline_access") {
			fmt.Fprint(w, `{"error":"test","error_description":"no offline_access"}`)
			return
		}
		fmt.Fprintf(w, `{"device_code":"dev","user_code":"WDJB-MJHT","verification_uri":"http://%s/login/device","expires_in":900,"interval":5}`, r.Host)
	case "/login/oauth/access_token":
		if r.FormValue("client_secret") != "" {
			fmt.Fprint(w, `{"error":"test","error_description":"sent a secret"}`)
			return
		}
		if r.FormValue("grant_type") == "refresh_token" {
			if r.FormValue("refresh_token") != f.refresh {
				fmt.Fprint(w, `{"error":"bad_refresh_token"}`)
				return
			}
			f.renewed++
			f.valid, f.refresh = fmt.Sprintf("access-%d", f.renewed), fmt.Sprintf("refresh-%d", f.renewed)
			json.NewEncoder(w).Encode(map[string]any{"access_token": f.valid, "refresh_token": f.refresh, "expires_in": 28800})
			return
		}
		reply := f.polls[0]
		f.polls = f.polls[1:]
		fmt.Fprint(w, reply)
	case "/user":
		if r.Header.Get("Authorization") != "Bearer "+f.valid {
			http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"login":"octocat","name":"Octo Cat","avatar_url":"https://example.com/a.png"}`)
	}
}

func setup(t *testing.T, f *fake, saved *Credentials) (*Client, *memStore, *[]time.Duration) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	store := &memStore{creds: saved}
	c := New(store)
	c.ClientID, c.WebURL, c.APIURL = "client", srv.URL, srv.URL
	waits := &[]time.Duration{}
	c.wait = func(ctx context.Context, d time.Duration) error {
		*waits = append(*waits, d)
		return ctx.Err()
	}
	return c, store, waits
}

const granted = `{"access_token":"access-0","refresh_token":"refresh-0","expires_in":28800}`

func TestSignIn(t *testing.T) {
	f := &fake{valid: "access-0", polls: []string{
		`{"error":"authorization_pending"}`, `{"error":"slow_down","interval":10}`, `not json`, granted}}
	c, store, waits := setup(t, f, nil)
	code, err := c.StartSignIn(t.Context())
	if err != nil || code.UserCode != "WDJB-MJHT" {
		t.Fatalf("%+v %v", code, err)
	}
	user, err := c.FinishSignIn(t.Context(), code)
	if err != nil || user.Login != "octocat" {
		t.Fatalf("%+v %v", user, err)
	}
	if want := []time.Duration{5 * time.Second, 5 * time.Second, 10 * time.Second, 10 * time.Second}; fmt.Sprint(*waits) != fmt.Sprint(want) {
		t.Fatalf("polled too fast: %v", *waits)
	}
	if store.creds == nil || store.creds.RefreshToken != "refresh-0" || store.creds.Expires.IsZero() || store.creds.User.Login != "octocat" {
		t.Fatalf("%+v", store.creds)
	}
	if err := c.SignOut(); err != nil || store.creds != nil {
		t.Fatalf("still saved after signing out: %v", err)
	}
	if err := c.Get(t.Context(), "/user", &User{}); !errors.Is(err, ErrSignedOut) {
		t.Fatalf("got %v", err)
	}
}

func TestSignInFailures(t *testing.T) {
	for reply, want := range map[string]string{
		`{"error":"access_denied"}`: "cancelled",
		`{"error":"expired_token"}`: "expired",
	} {
		c, store, _ := setup(t, &fake{polls: []string{reply}}, nil)
		code, err := c.StartSignIn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, err = c.FinishSignIn(t.Context(), code); err == nil || !strings.Contains(err.Error(), want) || store.creds != nil {
			t.Fatalf("%s: got %v", reply, err)
		}
	}
	c, _, _ := setup(t, &fake{}, nil)
	code, _ := c.StartSignIn(t.Context())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.FinishSignIn(ctx, code); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
	c.ClientID = ""
	if _, err := c.StartSignIn(t.Context()); !errors.Is(err, ErrNotRegistered) {
		t.Fatalf("got %v", err)
	}
}

func TestExplainsSetupMistakes(t *testing.T) {
	for reply, want := range map[string]string{
		`{"error":"Not Found"}`:            "client ID",
		`{"error":"device_flow_disabled"}`: "Enable Device Flow",
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, reply, http.StatusNotFound) }))
		c := New(&memStore{})
		c.ClientID, c.WebURL = "client", srv.URL
		if _, err := c.StartSignIn(t.Context()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", reply, err)
		}
		srv.Close()
	}
}

func TestRefusesSignInPageThatIsNotGitHub(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"device_code":"d","user_code":"u","verification_uri":"https://github.com.evil.example/login","expires_in":900}`)
	}))
	defer srv.Close()
	c := New(&memStore{})
	c.ClientID, c.WebURL = "client", srv.URL
	if _, err := c.StartSignIn(t.Context()); err == nil {
		t.Fatal("accepted another site's address")
	}
}

func old() *Credentials {
	return &Credentials{AccessToken: "old", RefreshToken: "refresh-0", Expires: time.Now().Add(time.Minute), User: User{Login: "octocat"}}
}

func TestRenewsOnceForManyRequests(t *testing.T) {
	f := &fake{refresh: "refresh-0"}
	c, store, _ := setup(t, f, old())
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if err := c.Get(t.Context(), "/user", &User{}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if f.renewed != 1 || store.creds.RefreshToken != "refresh-1" || store.creds.User.Login != "octocat" {
		t.Fatalf("renewed %d times, saved %+v", f.renewed, store.creds)
	}
}

func TestRenewsWhenGitHubRejectsTheToken(t *testing.T) {
	saved := old()
	saved.Expires = time.Now().Add(time.Hour)
	f := &fake{refresh: "refresh-0", valid: "something else"}
	c, _, _ := setup(t, f, saved)
	if err := c.Get(t.Context(), "/user", &User{}); err != nil || f.renewed != 1 {
		t.Fatalf("%v, renewed %d", err, f.renewed)
	}
}

func TestUsesTokenRenewedByAnotherCopyOfTheApp(t *testing.T) {
	f := &fake{refresh: "refresh-9", valid: "newer"}
	c, store, _ := setup(t, f, old())
	if _, err := c.CurrentUser(); err != nil {
		t.Fatal(err)
	}
	store.Save(&Credentials{AccessToken: "newer", RefreshToken: "refresh-9", Expires: time.Now().Add(time.Hour)})
	if err := c.Get(t.Context(), "/user", &User{}); err != nil || f.renewed != 0 {
		t.Fatalf("%v, renewed %d", err, f.renewed)
	}
}

func TestStaysSignedInWhenOfflineButNotWhenRevoked(t *testing.T) {
	f := &fake{down: true, refresh: "used"}
	c, store, _ := setup(t, f, old())
	if err := c.Get(t.Context(), "/user", &User{}); err == nil || store.creds == nil {
		t.Fatalf("an outage signed the user out: %v", err)
	}
	f.mu.Lock()
	f.down = false
	f.mu.Unlock()
	if err := c.Get(t.Context(), "/user", &User{}); err == nil || !strings.Contains(err.Error(), "expired") || store.creds != nil {
		t.Fatalf("got %v, saved %+v", err, store.creds)
	}
}

func TestKeyring(t *testing.T) {
	keyring.MockInit()
	k := Keyring{Service: "Slipstream test"}
	if c, err := k.Load(); c != nil || err != nil {
		t.Fatalf("%v %v", c, err)
	}
	want := old()
	if err := k.Save(want); err != nil {
		t.Fatal(err)
	}
	if got, err := k.Load(); err != nil || got.RefreshToken != want.RefreshToken || !got.Expires.Equal(want.Expires) {
		t.Fatalf("%+v %v", got, err)
	}
	if k.Delete() != nil || k.Delete() != nil {
		t.Fatal("deleting twice should be fine")
	}
}
