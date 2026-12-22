package github

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBuilds(t *testing.T) {
	var got []string
	c := signedIn(t, func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.RequestURI())
		switch {
		case strings.HasSuffix(r.URL.Path, "/jobs"):
			fmt.Fprint(w, `{"jobs":[{"id":7,"name":"windows","status":"in_progress","conclusion":null,"started_at":"2026-01-02T03:04:05Z","completed_at":null,
				"steps":[{"number":1,"name":"Build","status":"completed","conclusion":"failure","started_at":"2026-01-02T03:04:05Z","completed_at":"2026-01-02T03:04:09Z"},
				{"number":2,"name":"Test","status":"queued","conclusion":null,"started_at":null,"completed_at":null}]}]}`)
		case r.Method == "GET":
			fmt.Fprint(w, `{"workflow_runs":[{"id":30433642,"name":"Build","display_title":"Fix it","head_branch":"a&b","status":"completed","conclusion":"timed_out","run_number":5}]}`)
		default:
			w.WriteHeader(201)
			fmt.Fprint(w, `{}`)
		}
	})
	builds, err := c.Builds(t.Context(), repo, "a&b")
	if err != nil || len(builds) != 1 || builds[0].State != "failed" || builds[0].Title != "Fix it" || builds[0].ID != 30433642 {
		t.Fatalf("%+v %v", builds, err)
	}
	jobs, err := c.Jobs(t.Context(), repo, 5)
	if err != nil || jobs[0].State != "running" || jobs[0].Steps[0].State != "failed" || jobs[0].Steps[1].State != "waiting" || !jobs[0].Finished.IsZero() {
		t.Fatalf("%+v %v", jobs, err)
	}
	for _, err := range []error{c.Rerun(t.Context(), repo, 5, true), c.Rerun(t.Context(), repo, 5, false), c.StopBuild(t.Context(), repo, 5)} {
		if err != nil {
			t.Error(err)
		}
	}
	want := `GET /repos/o/r/actions/runs?branch=a%26b&per_page=40
GET /repos/o/r/actions/runs/5/jobs?per_page=100
POST /repos/o/r/actions/runs/5/rerun-failed-jobs
POST /repos/o/r/actions/runs/5/rerun
POST /repos/o/r/actions/runs/5/cancel`
	if strings.Join(got, "\n") != want {
		t.Error(strings.Join(got, "\n"))
	}
}

func TestStepLog(t *testing.T) {
	const log = "\ufeff2026-01-02T03:04:01.1234567Z ##[group]Set up\r\n" +
		"2026-01-02T03:04:05.1234567Z ##[group]Run go test\n" +
		"2026-01-02T03:04:05.2234567Z \x1b[36;1mgo test ./...\x1b[0m\n" +
		"2026-01-02T03:04:05.3234567Z ##[endgroup]\n" +
		"2026-01-02T03:04:06.1234567Z 10%\r100%\n" +
		"no time on this one\n" +
		"2026-01-02T03:04:07.1234567Z ##[error]It broke\n" +
		"2026-01-02T03:04:07.2234567Z Post job cleanup\n" +
		"2026-01-02T03:04:09.1234567Z Later\n"
	store := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("sent the sign-in to another site")
		}
		fmt.Fprint(w, log)
	}))
	defer store.Close()
	c := signedIn(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/o/r/actions/jobs/7/logs" || r.Header.Get("Authorization") != "Bearer a" {
			t.Error(r.URL.Path)
		}
		// A different name for the same computer, so that it counts as another site.
		http.Redirect(w, r, strings.Replace(store.URL, "127.0.0.1", "localhost", 1), http.StatusFound)
	})
	at := func(s int) time.Time { return time.Date(2026, 1, 2, 3, 4, s, 0, time.UTC) }
	got, err := c.StepLog(t.Context(), repo, 7, JobStep{State: "failed", Started: at(5).Add(time.Millisecond), Finished: at(7)})
	if err != nil {
		t.Fatal(err)
	}
	want := `[{Run go test command} {go test ./... } {100% } {no time on this one } {It broke error}]`
	if fmt.Sprint(got.Lines) != want || got.Cut {
		t.Errorf("%v", got)
	}

	var long strings.Builder
	for i := range 3000 {
		fmt.Fprintf(&long, "2026-01-02T03:04:05.1Z %d\n", i)
	}
	got, err = readLog(strings.NewReader(long.String()+"2026-01-02T03:04:05.1Z "+strings.Repeat("x", 200_000)), JobStep{Started: at(5), Finished: at(5)})
	if err != nil || len(got.Lines) != maxLogLines || !got.Cut || got.Lines[0].Text != "2501" || len(got.Lines[499].Text) > maxLogText+3 {
		t.Errorf("%d %v", len(got.Lines), err)
	}

	gone := signedIn(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusGone) })
	if _, err := gone.StepLog(t.Context(), repo, 7, JobStep{}); err == nil || !strings.Contains(err.Error(), "no longer") {
		t.Error(err)
	}
}
