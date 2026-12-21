package main

import (
	"context"
	"errors"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/vxpzr/slipstream/internal/github"
)

// AccountService signs the user in and out of GitHub. The token itself never
// reaches the interface.
type AccountService struct {
	app    *application.App
	github *github.Client

	mu     sync.Mutex
	code   *github.DeviceCode
	cancel context.CancelFunc
}

type Account struct {
	Login  string `json:"login"`
	Name   string `json:"name"`
	Avatar string `json:"avatar"`
}

func NewAccountService() *AccountService {
	return &AccountService{github: github.New(github.Keyring{Service: keyringService})}
}

// keyringService can be changed when building, so tests never touch a real sign-in.
var keyringService = "Slipstream"

func toAccount(u *github.User) *Account {
	if u == nil {
		return nil
	}
	return &Account{Login: u.Login, Name: u.Name, Avatar: u.AvatarURL}
}

// Current is who is signed in, or nil.
func (s *AccountService) Current() (*Account, error) {
	user, err := s.github.CurrentUser()
	return toAccount(user), err
}

// StartSignIn returns the code for the user to enter on GitHub. Follow it with FinishSignIn.
func (s *AccountService) StartSignIn(ctx context.Context) (string, error) {
	s.CancelSignIn()
	code, err := s.github.StartSignIn(ctx)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.code = code
	return code.UserCode, nil
}

// OpenSignInPage opens GitHub's page for entering the code in the user's browser.
func (s *AccountService) OpenSignInPage() error {
	s.mu.Lock()
	code := s.code
	s.mu.Unlock()
	if code == nil {
		return errors.New("Start signing in first.")
	}
	return s.app.Browser.OpenURL(code.URL)
}

// FinishSignIn waits for the user. It returns nil if the sign-in was cancelled.
func (s *AccountService) FinishSignIn(ctx context.Context) (*Account, error) {
	s.mu.Lock()
	code := s.code
	if code == nil {
		s.mu.Unlock()
		return nil, nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.cancel = cancel
	s.mu.Unlock()

	user, err := s.github.FinishSignIn(ctx, code)
	if errors.Is(err, context.Canceled) {
		return nil, nil
	}
	return toAccount(user), err
}

func (s *AccountService) CancelSignIn() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
	s.code, s.cancel = nil, nil
}

func (s *AccountService) SignOut() error { return s.github.SignOut() }
