package git

import (
	"context"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// GitHubToken gives the token of whoever is signed in to GitHub, or nothing. Git for
// Windows comes with a helper that signs in by itself. Elsewhere there is usually none,
// so Git borrows this one for github.com.
var GitHubToken func(context.Context) string

var (
	lendSignIn = runtime.GOOS != "windows"
	signInHost = "https://github.com"
)

// The empty helper clears the list first. Any other would be handed the token to keep,
// and would then go on offering it after it has expired.
const signInHelper = `!f() { if [ "$1" = get ]; then echo username=x-access-token; echo "password=$SLIPSTREAM_TOKEN"; fi; }; f`

// signIn is what to add to Git's environment so that it can use the sign-in. The token
// goes there and not on the command line, which other users of the computer can see.
func signIn(ctx context.Context, command string) []string {
	if !lendSignIn || GitHubToken == nil || !slices.Contains([]string{"clone", "fetch", "pull", "push"}, command) {
		return nil
	}
	token := GitHubToken(ctx)
	if token == "" || strings.ContainsAny(token, "\r\n") {
		return nil
	}
	n, _ := strconv.Atoi(os.Getenv("GIT_CONFIG_COUNT")) // the user may have some of their own
	key := "credential." + signInHost + ".helper"
	return []string{
		"SLIPSTREAM_TOKEN=" + token,
		"GIT_CONFIG_COUNT=" + strconv.Itoa(n+2),
		"GIT_CONFIG_KEY_" + strconv.Itoa(n) + "=" + key, "GIT_CONFIG_VALUE_" + strconv.Itoa(n) + "=",
		"GIT_CONFIG_KEY_" + strconv.Itoa(n+1) + "=" + key, "GIT_CONFIG_VALUE_" + strconv.Itoa(n+1) + "=" + signInHelper,
	}
}

// explain puts the errors people meet when signing in into words that help.
func explain(message string) string {
	switch {
	case strings.Contains(message, "could not read Username for '"+signInHost), strings.Contains(message, "could not read Password for '"):
		return "GitHub needs to know who you are. Sign in to GitHub in Slipstream, then try again."
	case strings.Contains(message, "without `workflow` scope"):
		return "Your GitHub sign-in is from before Slipstream could push workflow files. Sign out in Settings, sign in again, then push."
	}
	return message
}
