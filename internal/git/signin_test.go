package git

import (
	"context"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Not parallel, because it changes how every command signs in.
func TestSignInForPrivateRepositories(t *testing.T) {
	out, err := exec.Command("git", "--exec-path").Output()
	must(t, err)
	backend := filepath.Join(strings.TrimSpace(string(out)), "git-http-backend")
	if runtime.GOOS == "windows" {
		backend += ".exe"
	}
	if _, err := os.Stat(backend); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("this Git can't act as a server, so signing in was not tested")
		}
		t.Skip("this Git can't act as a server")
	}
	root := t.TempDir()
	gitIn(t, root, "init", "-q", "--bare", "-b", "main", "private.git")
	gitIn(t, filepath.Join(root, "private.git"), "config", "http.receivepack", "true")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, password, _ := r.BasicAuth(); user != "x-access-token" || password != "secret" {
			w.Header().Set("WWW-Authenticate", `Basic realm="GitHub"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		(&cgi.Handler{Path: backend, Env: []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1"}, InheritEnv: []string{"PATH", "SystemRoot"}}).ServeHTTP(w, r)
	}))
	defer server.Close()

	// A helper of the user's own, which must not be given the token to keep.
	kept := filepath.ToSlash(filepath.Join(t.TempDir(), "kept"))
	config := filepath.Join(t.TempDir(), "config")
	must(t, os.WriteFile(config, []byte("[user]\n\tname = Test\n\temail = test@example.com\n[credential]\n\thelper = \"!f() { [ $1 = store ] && cat > '"+kept+"'; }; f\"\n"), 0o600))
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	token := ""
	oldLend, oldHost, oldToken := lendSignIn, signInHost, GitHubToken
	defer func() { lendSignIn, signInHost, GitHubToken = oldLend, oldHost, oldToken }()
	lendSignIn, signInHost, GitHubToken = true, server.URL, func(context.Context) string { return token }

	address, dir := server.URL+"/private.git", filepath.Join(t.TempDir(), "copy")
	quiet := func(string, int) {}
	if err := Clone(ctx, address, dir, quiet); err == nil || !strings.Contains(err.Error(), "Sign in to GitHub") {
		t.Fatalf("signed out, cloning gave %v", err)
	}
	token = "secret"
	must(t, Clone(ctx, address, dir, quiet))
	r, err := Open(ctx, dir)
	must(t, err)
	write(t, r, "a.txt", "one\n")
	commit(t, r, "First", "a.txt")
	must(t, r.Push(ctx))
	must(t, r.Fetch(ctx))
	must(t, r.Pull(ctx))
	if _, err := os.Stat(kept); err == nil {
		t.Error("the token was handed to another helper")
	}
	if text, _ := os.ReadFile(filepath.Join(dir, ".git", "config")); strings.Contains(string(text), "secret") {
		t.Error("the token was saved in the repository")
	}
	token = ""
	if err := r.Fetch(ctx); err == nil || !strings.Contains(err.Error(), "Sign in to GitHub") {
		t.Errorf("signed out, fetching gave %v", err)
	}
}
