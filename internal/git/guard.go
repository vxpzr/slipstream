package git

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// GitHub warns about files over the first size and refuses ones over the second.
const (
	largeFile   = 50 << 20
	maxFile     = 100 << 20
	maxFindings = 50
)

// Finding is something in the next commit that may not belong there.
type Finding struct {
	Path string `json:"path"`
	Kind string `json:"kind"` // secret, private for a file that usually holds secrets, large, or refused
	What string `json:"what"`
	Line int    `json:"line"` // for a secret
	Hint string `json:"hint"` // the start of a secret, to recognise it by
	Size int64  `json:"size"` // for a large file, in bytes
}

const privateKey = "a private key"

type secretRule struct {
	what string
	// Text that is always there, in lower case. Looking for it first is much quicker.
	// Without any, dottedToken decides.
	sign    []string
	pattern *regexp.Regexp // its last group is the secret, or else all of it
	check   func(line, secret string) bool
}

var secretRules = []secretRule{
	{"a GitHub token", []string{"ghp_", "gho_", "ghu_", "ghs_", "ghr_", "github_pat_"}, regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{60,})`), nil},
	{"a GitLab token", []string{"glpat-"}, regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}`), nil},
	{"an AWS access key", []string{"akia", "asia"}, regexp.MustCompile(`\b(?:AKIA|ASIA)[A-Z2-7]{16}\b`), nil},
	{"an AWS secret key", []string{"secret"}, regexp.MustCompile(`(?i)aws_?secret_?(?:access_?)?key["']?\s*[:=]\s*["']?([A-Za-z0-9/+]{40})(?:[^A-Za-z0-9/+=]|$)`), nil},
	{"a Google API key", []string{"aiza"}, regexp.MustCompile(`\bAIza[A-Za-z0-9_-]{35}`), nil},
	{"a Slack token", []string{"xox"}, regexp.MustCompile(`\bxox[abeoprs]-[A-Za-z0-9-]{20,}`), nil},
	{"a Slack webhook", []string{"hooks.slack.com"}, regexp.MustCompile(`https://hooks\.slack\.com/services/(T[A-Z0-9]+/B[A-Z0-9]+/[A-Za-z0-9]{20,})`), nil},
	{"a Discord webhook", []string{"/api/webhooks/"}, regexp.MustCompile(`discord(?:app)?\.com/api/webhooks/\d{16,}/([A-Za-z0-9_-]{60,})`), nil},
	{"a Discord bot token", nil, regexp.MustCompile(`\b[MNO][A-Za-z0-9_-]{23,27}\.[A-Za-z0-9_-]{6}\.[A-Za-z0-9_-]{27,38}\b`), random},
	{"a live Stripe key", []string{"k_live_"}, regexp.MustCompile(`\b[sr]k_live_[A-Za-z0-9]{16,}`), nil},
	{"an Anthropic API key", []string{"sk-ant-"}, regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}`), nil},
	{"an OpenAI API key", []string{"sk-proj-", "sk-svcacct-", "sk-admin-"}, regexp.MustCompile(`\bsk-(?:proj|svcacct|admin)-[A-Za-z0-9_-]{20,}`), nil},
	{"an npm token", []string{"npm_"}, regexp.MustCompile(`\bnpm_[A-Za-z0-9]{36}\b`), nil},
	{"a PyPI token", []string{"pypi-"}, regexp.MustCompile(`\bpypi-AgE[A-Za-z0-9_-]{50,}`), nil},
	{"a SendGrid key", []string{"sg."}, regexp.MustCompile(`\bSG\.[A-Za-z0-9_-]{20,24}\.[A-Za-z0-9_-]{40,46}`), nil},
	{privateKey, []string{"private key"}, regexp.MustCompile(`-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY(?: BLOCK)?-----`), nil},
	{"a database password", []string{"://"}, regexp.MustCompile(`(?i)\b(?:postgres(?:ql)?|mysql|mariadb|mongodb(?:\+srv)?|rediss?|amqps?)://[^\s:/@"'<>]*:([^\s@"'/<>]{4,})@`), remotePassword},
	{"a password or key", []string{"key", "secret", "token", "passw"}, regexp.MustCompile(`(?i)(?:api_?-?key|access_?-?key|secret|token|passw(?:or)?d)[A-Za-z0-9_]*["']?\s*(?::=|[:=])\s*["']([A-Za-z0-9/+_=-]{24,})["']`), random},
}

var placeholder = regexp.MustCompile(`(?i)example|sample|placeholder|change.?me|your[-_]|dummy|x{5,}|\*{3,}|0{8,}|12345678|^(?:password|postgres|secret|root|admin|user|test|pass)\d*$|^[$%{]`)

func remotePassword(line, _ string) bool {
	return !strings.Contains(line, "@localhost") && !strings.Contains(line, "@127.0.0.1")
}

// random tells a real key from a name such as "my-access-token-setting".
func random(_, s string) bool {
	seen := map[rune]float64{}
	digits, letters := false, false
	for _, c := range s {
		seen[c]++
		digits = digits || c >= '0' && c <= '9'
		letters = letters || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
	}
	bits := 0.0
	for _, n := range seen {
		p := n / float64(len(s))
		bits -= p * math.Log2(p)
	}
	return digits && letters && bits > 3.6
}

// dottedToken reports whether a line has two dots with exactly six characters between
// them, as Discord's tokens do.
func dottedToken(line string) bool {
	for i := strings.IndexByte(line, '.'); i >= 0 && i+7 < len(line); {
		if line[i+7] == '.' && i >= 24 {
			return true
		}
		next := strings.IndexByte(line[i+1:], '.')
		if next < 0 {
			return false
		}
		i += 1 + next
	}
	return false
}

// findSecret returns what kind of secret a line holds, and the secret. Both are empty
// if it holds none.
func findSecret(line string) (what, secret string) {
	lower := strings.ToLower(line)
	for _, rule := range secretRules {
		signed := rule.sign == nil && dottedToken(line)
		for _, s := range rule.sign {
			signed = signed || strings.Contains(lower, s)
		}
		if !signed {
			continue
		}
		for _, m := range rule.pattern.FindAllStringSubmatch(line, -1) {
			if found := m[len(m)-1]; !placeholder.MatchString(found) && (rule.check == nil || rule.check(line, found)) {
				return rule.what, found
			}
		}
	}
	return "", ""
}

// privateFile reports whether a file with this name usually holds secrets.
func privateFile(p string) bool {
	name := strings.ToLower(path.Base(p))
	if name == ".env" || strings.HasPrefix(name, ".env.") {
		for _, safe := range []string{"example", "sample", "template", "dist", "defaults", "schema"} {
			if strings.Contains(name, safe) {
				return false
			}
		}
		return true
	}
	switch name {
	case "id_rsa", "id_dsa", "id_ecdsa", "id_ed25519", ".netrc", ".pgpass", ".git-credentials":
		return true
	}
	switch path.Ext(name) {
	case ".p12", ".pfx", ".jks", ".keystore", ".ppk", ".kdbx":
		return true
	}
	return false
}

// CheckStaged looks through what is about to be committed for secrets, files that
// usually hold them, and files too large for GitHub. Only new lines are read, so
// it says nothing about what is already in the history.
func (r *Repo) CheckStaged(ctx context.Context) ([]Finding, error) {
	flags := []string{"--cached", "--no-renames", "--no-ext-diff", "--no-textconv", "--no-color", "--ignore-submodules=none", "--submodule=short", "--diff-filter=AMT"}
	res, err := r.read(ctx, append(append([]string{"diff"}, flags...), "--raw", "--no-abbrev", "-z")...)
	if err != nil {
		return nil, err
	}
	if res.truncated {
		return nil, errors.New("There are too many files to check.")
	}
	out := []Finding{}
	var paths []string // one for each "diff --git" in the patch
	var ids strings.Builder
	byID := map[string][]string{}
	f := strings.Split(res.out, "\x00")
	for i := 0; i+1 < len(f); i += 2 {
		meta, p := strings.Fields(f[i]), f[i+1]
		if len(meta) != 5 {
			return nil, errors.New("Git described the changes in a way Slipstream can't read.")
		}
		paths = append(paths, p)
		if meta[4] == "T" {
			paths = append(paths, p) // shown as a deletion and an addition
		}
		if meta[4] == "A" && privateFile(p) {
			out = append(out, Finding{Path: p, Kind: "private", What: "usually holds passwords or keys"})
		}
		if meta[1] != "160000" { // not a repository inside this one
			byID[meta[3]] = append(byID[meta[3]], p)
			ids.WriteString(meta[3] + "\n")
		}
	}
	if len(paths) == 0 {
		return out, nil
	}
	if ids.Len() > 0 {
		sizes, err := runWith(ctx, directGit(), r.Path, quickTimeout, ids.String(), "cat-file", "--batch-check=%(objectname) %(objectsize)")
		if err != nil {
			return nil, err
		}
		for line := range strings.Lines(sizes.out) {
			id, text, _ := strings.Cut(strings.TrimSpace(line), " ")
			size, _ := strconv.ParseInt(text, 10, 64)
			if size <= largeFile {
				continue
			}
			kind, what := "large", "GitHub advises against files over 50 MB"
			if size > maxFile {
				kind, what = "refused", "GitHub refuses files over 100 MB"
			}
			for _, p := range byID[id] {
				out = append(out, Finding{Path: p, Kind: kind, What: what, Size: size})
			}
			delete(byID, id) // the same contents can be staged twice
		}
	}

	// The patch can be far too big to hold, so it is read as Git writes it.
	from, to := io.Pipe()
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		to.CloseWithError(runTo(ctx, directGit(), r.Path, slowTimeout, "", to, append(append([]string{"diff"}, flags...), "--unified=0")...))
	}()
	defer from.Close()
	secrets, err := scanPatch(from, paths, maxFindings)
	return append(out, secrets...), err
}

// scanPatch finds secrets in the lines a patch adds.
func scanPatch(patch io.Reader, paths []string, limit int) ([]Finding, error) {
	in := bufio.NewReaderSize(patch, 64<<10)
	var out []Finding
	file, line, inHunk := -1, 0, false
	for len(out) < limit {
		text, err := in.ReadString('\n')
		if text == "" && err != nil {
			if err == io.EOF {
				err = nil
			}
			return out, err
		}
		switch {
		case strings.HasPrefix(text, "diff --git "):
			file++
			inHunk = false
		case strings.HasPrefix(text, "@@ "):
			// @@ -12,3 +14,2 @@
			_, after, _ := strings.Cut(text, " +")
			line = 0
			fmt.Sscanf(after, "%d", &line)
			inHunk = true
		case inHunk && text[0] == ' ':
			line++
		case inHunk && text[0] == '+':
			if what, secret := findSecret(strings.TrimRight(text[1:], "\r\n")); what != "" && file < len(paths) {
				found := Finding{Path: paths[file], Kind: "secret", What: what, Line: line}
				if what != privateKey {
					found.Hint = secret[:min(len(secret)/3, 8)] + "…"
				}
				out = append(out, found)
			}
			line++
		}
	}
	return out, nil
}
