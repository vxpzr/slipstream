package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The secrets here are made up, and put together as the test runs so that nothing
// mistakes this file for a leak.
var (
	fake  = strings.Repeat("aB3dE6gH9k", 12)
	mixed = "q7Rk2LxZ9vT4" + "mWc8NbY1pHs6JdF3gKe5"
)

func TestFindSecret(t *testing.T) {
	for line, want := range map[string]string{
		"token = gh" + "p_" + fake[:36]:                                           "a GitHub token",
		"github_" + "pat_" + fake[:82]:                                            "a GitHub token",
		"id: AK" + "IA2B3CDEFGHIJ4KLMN":                                           "an AWS access key",
		"AWS_SECRET_ACCESS_KEY=" + fake[:40]:                                      "an AWS secret key",
		"sk_" + "live_" + fake[:24]:                                               "a live Stripe key",
		"sk-" + "ant-api03-" + fake[:60]:                                          "an Anthropic API key",
		"-----BEGIN RSA " + "PRIVATE KEY-----":                                    "a private key",
		"postgres://app:" + "Tr0ub4dor@db.shop.io/x":                              "a database password",
		`"apiKey": "` + mixed + `"`:                                               "a password or key",
		`password := "` + mixed[4:] + `"`:                                         "a password or key",
		`run("MTk4NjIyNDgzNDcxOTI1MjQ4.` + `Cl2FMQ.ZnCjm1XVW7vRze4b7Cq4se7kKWs")`: "a Discord bot token",
		"-----BEGIN PUBLIC KEY-----":                                              "",
		"postgres://user:password@db/x":                                           "",
		"postgres://app:Tr0ub4dor@localhost/x":                                    "",
		"postgres://app:${DB_PASS}@db/x":                                          "",
		"AKIAIOSFODNN7EXAMPLE":                                                    "",
		`token: "settings-page-access-token-label"`:                               "",
		`secret = os.Getenv("MY_VERY_LONG_SECRET_NAME_2")`:                        "",
		`"integrity": "sha512-` + fake[:86] + `=="`:                               "",
		`const apiKey = process.env.API_KEY_FOR_THE_SHOP_2`:                       "",
		`apiKey: "your-api-key-goes-here-1234567890ab"`:                           "",
		"https://github.com/vxpzr/slipstream/commit/" + "0a06b52f1e":              "",
	} {
		if got, _ := findSecret(line); got != want {
			t.Errorf("%s: got %q, want %q", line, got, want)
		}
	}
}

func TestCheckStaged(t *testing.T) {
	r := newRepo(t)
	key := "key = gh" + "p_" + fake[:36] + "\n"
	write(t, r, "old.txt", key)
	write(t, r, "code.txt", "a\nb\nc\n")
	write(t, r, "turns.txt", "x\n")
	commit(t, r, "base", "old.txt", "code.txt", "turns.txt")

	write(t, r, "old.txt", key+"more\n") // was already there
	write(t, r, "code.txt", "a\n+++ not a header\nb\n"+key+"c\n")
	write(t, r, "dir/b ü.txt", "x\n"+key) // a name that Git quotes
	write(t, r, ".env", "A=1\n")
	write(t, r, ".env.example", "A=\n")
	write(t, r, "not staged.txt", key)
	big, err := os.Create(filepath.Join(r.Path, "video.bin"))
	must(t, err)
	must(t, big.Truncate(maxFile+1))
	must(t, big.Close())
	gitIn(t, r.Path, "config", "core.bigFileThreshold", "1m")
	names := []string{"old.txt", "code.txt", ".env", ".env.example", "video.bin", "dir"}
	must(t, r.Stage(ctx, names))
	// A file that turns into a link shows up twice in the patch.
	gitIn(t, r.Path, "update-index", "--cacheinfo", "120000,"+strings.TrimSpace(hashOf(t, r, "x"))+",turns.txt")
	write(t, r, "z.txt", key)
	must(t, r.Stage(ctx, []string{"z.txt"}))

	found, err := r.CheckStaged(ctx)
	must(t, err)
	got := map[string]Finding{}
	for _, f := range found {
		got[f.Kind+" "+f.Path] = f
	}
	if len(found) != 5 || got["private .env"].What == "" || got["refused video.bin"].Size != maxFile+1 ||
		got["secret code.txt"].Line != 4 || got["secret z.txt"].Line != 1 || !strings.HasPrefix(got["secret z.txt"].Hint, "gh"+"p_") {
		t.Fatalf("%+v", found)
	}
}

func hashOf(t *testing.T, r *Repo, text string) string {
	t.Helper()
	res, err := run(ctx, r.Path, quickTimeout, text, "hash-object", "-w", "--stdin")
	must(t, err)
	return res.out
}

func TestCheckStagedBeforeFirstCommit(t *testing.T) {
	r := newRepo(t)
	if found, err := r.CheckStaged(ctx); err != nil || len(found) != 0 {
		t.Fatalf("%v %v", found, err)
	}
	write(t, r, "id_ed25519", "-----BEGIN OPENSSH "+"PRIVATE KEY-----\n")
	must(t, r.Stage(ctx, []string{"id_ed25519"}))
	if found, err := r.CheckStaged(ctx); err != nil || len(found) != 2 || found[1].Hint != "" {
		t.Fatalf("%v %v", found, err)
	}
}
