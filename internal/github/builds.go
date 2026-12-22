package github

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/vxpzr/slipstream/internal/git"
)

// Build is one run of a GitHub Actions workflow.
type Build struct {
	ID      int64     `json:"id"`
	Name    string    `json:"name"`  // the workflow
	Title   string    `json:"title"` // usually the commit's subject
	Branch  string    `json:"branch"`
	SHA     string    `json:"sha"`
	Event   string    `json:"event"`
	State   string    `json:"state"` // passed, failed, stopped, skipped, waiting or running
	Number  int       `json:"number"`
	Attempt int       `json:"attempt"`
	Started time.Time `json:"started"`
	Updated time.Time `json:"updated"`
	URL     string    `json:"url"`
}

type Job struct {
	ID       int64     `json:"id"`
	Name     string    `json:"name"`
	State    string    `json:"state"`
	Started  time.Time `json:"started"`
	Finished time.Time `json:"finished"`
	URL      string    `json:"url"`
	Steps    []JobStep `json:"steps"`
}

type JobStep struct {
	Number   int       `json:"number"`
	Name     string    `json:"name"`
	State    string    `json:"state"`
	Started  time.Time `json:"started"`
	Finished time.Time `json:"finished"`
}

func buildState(status, conclusion string) string {
	switch status {
	case "completed":
		switch conclusion {
		case "success":
			return "passed"
		case "skipped", "neutral":
			return "skipped"
		case "cancelled", "stale":
			return "stopped"
		case "action_required":
			return "waiting"
		}
		return "failed"
	case "in_progress":
		return "running"
	}
	return "waiting"
}

// run is a build the way GitHub gives it.
type run struct {
	ID           int64
	Name         string
	DisplayTitle string `json:"display_title"`
	HeadBranch   string `json:"head_branch"`
	HeadSHA      string `json:"head_sha"`
	Event        string
	Status       string
	Conclusion   string
	RunNumber    int       `json:"run_number"`
	RunAttempt   int       `json:"run_attempt"`
	RunStartedAt time.Time `json:"run_started_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	HTMLURL      string    `json:"html_url"`
}

func (r *run) build() Build {
	return Build{ID: r.ID, Name: r.Name, Title: cmp.Or(r.DisplayTitle, r.Name), Branch: r.HeadBranch, SHA: r.HeadSHA, Event: r.Event,
		State: buildState(r.Status, r.Conclusion), Number: r.RunNumber, Attempt: r.RunAttempt, Started: r.RunStartedAt, Updated: r.UpdatedAt, URL: r.HTMLURL}
}

// Builds lists the latest builds, of one branch if it is given.
func (c *Client) Builds(ctx context.Context, repo git.Slug, branch string) ([]Build, error) {
	q := url.Values{"per_page": {"40"}}
	if branch != "" {
		q.Set("branch", branch)
	}
	var reply struct {
		Runs []run `json:"workflow_runs"`
	}
	if err := c.Get(ctx, repoPath(repo)+"/actions/runs?"+q.Encode(), &reply); err != nil {
		return nil, err
	}
	out := []Build{}
	for _, r := range reply.Runs {
		out = append(out, r.build())
	}
	return out, nil
}

// Build looks one build up.
func (c *Client) Build(ctx context.Context, repo git.Slug, id int64) (*Build, error) {
	var r run
	if err := c.Get(ctx, fmt.Sprintf("%s/actions/runs/%d", repoPath(repo), id), &r); err != nil {
		return nil, err
	}
	b := r.build()
	return &b, nil
}

// Jobs lists what a build is made of, as of its latest attempt.
func (c *Client) Jobs(ctx context.Context, repo git.Slug, build int64) ([]Job, error) {
	var reply struct {
		Jobs []struct {
			ID          int64
			Name        string
			Status      string
			Conclusion  string
			StartedAt   time.Time `json:"started_at"`
			CompletedAt time.Time `json:"completed_at"`
			HTMLURL     string    `json:"html_url"`
			Steps       []struct {
				Number      int
				Name        string
				Status      string
				Conclusion  string
				StartedAt   time.Time `json:"started_at"`
				CompletedAt time.Time `json:"completed_at"`
			}
		}
	}
	if err := c.Get(ctx, fmt.Sprintf("%s/actions/runs/%d/jobs?per_page=100", repoPath(repo), build), &reply); err != nil {
		return nil, err
	}
	out := []Job{}
	for _, j := range reply.Jobs {
		job := Job{ID: j.ID, Name: j.Name, State: buildState(j.Status, j.Conclusion), Started: j.StartedAt, Finished: j.CompletedAt, URL: j.HTMLURL, Steps: []JobStep{}}
		for _, s := range j.Steps {
			job.Steps = append(job.Steps, JobStep{s.Number, s.Name, buildState(s.Status, s.Conclusion), s.StartedAt, s.CompletedAt})
		}
		out = append(out, job)
	}
	return out, nil
}

// Rerun starts a build again: all of it, or only the jobs that failed.
func (c *Client) Rerun(ctx context.Context, repo git.Slug, build int64, failed bool) error {
	what := "rerun"
	if failed {
		what = "rerun-failed-jobs"
	}
	return c.call(ctx, http.MethodPost, fmt.Sprintf("%s/actions/runs/%d/%s", repoPath(repo), build, what), nil, nil)
}

func (c *Client) StopBuild(ctx context.Context, repo git.Slug, build int64) error {
	return c.call(ctx, http.MethodPost, fmt.Sprintf("%s/actions/runs/%d/cancel", repoPath(repo), build), nil, nil)
}

// StepLog is the end of what a step printed.
type StepLog struct {
	Lines []LogLine `json:"lines"`
	Cut   bool      `json:"cut"` // there was more before this
}

type LogLine struct {
	Text string `json:"text"`
	Kind string `json:"kind"` // error, warning, command, or empty
}

const (
	maxLogLines = 500
	maxLogText  = 2000
)

// StepLog reads the end of a finished step's log. GitHub only has logs for whole jobs,
// so the step is picked out by its times.
func (c *Client) StepLog(ctx context.Context, repo git.Slug, job int64, step JobStep) (*StepLog, error) {
	token, err := c.token(ctx, "")
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s%s/actions/jobs/%d/logs", c.APIURL, repoPath(repo), job), nil)
	if err != nil {
		return nil, err
	}
	// Go leaves this out when GitHub sends the request on to where it keeps its logs.
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "Slipstream")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, errors.New("GitHub could not be reached. Check your internet connection.")
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return nil, errors.New("GitHub no longer has this log, or it isn't ready yet.")
	case res.StatusCode >= 300:
		return nil, fmt.Errorf("GitHub refused to send this log (%d).", res.StatusCode)
	}
	return readLog(res.Body, step)
}

var (
	logTime = regexp.MustCompile(`^\x{FEFF}?(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d)\.\d+Z ?`)
	ansi    = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
)

func readLog(from io.Reader, step JobStep) (*StepLog, error) {
	out := &StepLog{Lines: []LogLine{}}
	first, last := step.Started.UTC().Truncate(time.Second), step.Finished.UTC()
	in := false
	lines := bufio.NewReaderSize(from, 64<<10)
	for {
		raw, more, err := lines.ReadLine()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errors.New("The connection to GitHub was interrupted.")
		}
		text := string(raw)
		for more && err == nil { // the rest of a very long line
			_, more, err = lines.ReadLine()
		}
		if m := logTime.FindStringSubmatch(text); m != nil {
			at, _ := time.Parse("2006-01-02T15:04:05", m[1])
			in = !at.Before(first) && (last.IsZero() || !at.After(last))
			text = text[len(m[0]):]
		}
		if !in {
			continue
		}
		line := LogLine{Text: strings.TrimRight(ansi.ReplaceAllString(text, ""), "\r")}
		// A carriage return starts the line again, as progress bars do.
		if i := strings.LastIndexByte(line.Text, '\r'); i >= 0 {
			line.Text = line.Text[i+1:]
		}
		for mark, kind := range map[string]string{"##[error]": "error", "##[warning]": "warning", "##[group]": "command", "[command]": "command", "##[endgroup]": "end", "##[debug]": "", "##[notice]": ""} {
			if rest, ok := strings.CutPrefix(line.Text, mark); ok {
				line = LogLine{rest, kind}
				break
			}
		}
		if line.Kind == "end" {
			continue
		}
		if len(line.Text) > maxLogText {
			line.Text = line.Text[:maxLogText] + "…"
		}
		line.Text = strings.ToValidUTF8(line.Text, "\uFFFD")
		out.Lines = append(out.Lines, line)
		if len(out.Lines) > 2*maxLogLines {
			out.Lines = append(out.Lines[:0], out.Lines[len(out.Lines)-maxLogLines:]...)
			out.Cut = true
		}
	}
	// Steps can share a second, so the next one may have crept in. A failed step ends
	// with its error.
	if step.State == "failed" {
		for i := len(out.Lines) - 1; i >= 0; i-- {
			if out.Lines[i].Kind == "error" {
				out.Lines = out.Lines[:i+1]
				break
			}
		}
	}
	if n := len(out.Lines); n > maxLogLines {
		out.Lines, out.Cut = out.Lines[n-maxLogLines:], true
	}
	return out, nil
}
