package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/vxpzr/slipstream/internal/build"
)

// pretendRun is a build on the stand-in for GitHub. It ends after a few looks.
type pretendRun struct {
	id           int
	event, state string // passed, failed, or how it ends once looks are over
	looks        int
	keeps        string
}

func (r *pretendRun) status() (string, string) {
	if r.looks > 0 {
		return "in_progress", ""
	}
	return "completed", r.state
}

func gitHubRig(t *testing.T, started *pretendRun, runs ...*pretendRun) (*buildRig, *[]string) {
	lookAgain, startWait = 10*time.Millisecond, 300*time.Millisecond
	b := newBuildRig(t, "exit 1") // nothing may run here
	data, _ := json.Marshal(map[string]build.Recipe{build.Here(): {Build: []string{"exit 1"}, Files: map[string]string{"x": "App-{version}.txt"}, GitHub: "build.yml"}})
	b.write(".slipstream/release.json", string(data))
	b.git("commit", "-qam", "Use GitHub")
	b.release()
	asked := &[]string{}
	b.actions = func(w http.ResponseWriter, r *http.Request) {
		one := func(run *pretendRun) map[string]any {
			status, conclusion := run.status()
			return map[string]any{"id": run.id, "run_number": run.id, "head_sha": b.commit, "event": run.event, "status": status, "conclusion": conclusion}
		}
		path := strings.TrimPrefix(r.URL.Path, "/repos/o/r/")
		var run *pretendRun
		for _, x := range runs {
			if strings.HasPrefix(path, fmt.Sprintf("actions/runs/%d", x.id)) {
				run = x
			}
		}
		switch {
		case strings.HasSuffix(path, "/branches-where-head"):
			fmt.Fprint(w, `[{"name":"main"}]`)
		case strings.HasSuffix(path, "/dispatches"):
			*asked = append(*asked, "start")
			if started != nil {
				runs = append([]*pretendRun{started}, runs...)
			}
			w.WriteHeader(204)
		case strings.HasSuffix(path, "/cancel"):
			*asked = append(*asked, "cancel")
			w.WriteHeader(202)
		case strings.HasSuffix(path, "/runs"):
			all := []any{}
			for _, x := range runs {
				all = append(all, one(x))
			}
			json.NewEncoder(w).Encode(map[string]any{"workflow_runs": all})
		case strings.HasSuffix(path, "/jobs"):
			fmt.Fprint(w, `{"jobs":[{"id":1,"name":"windows","status":"queued"}]}`)
		case strings.HasSuffix(path, "/zip"):
			fmt.Fprint(w, "from GitHub")
		case strings.HasSuffix(path, "/artifacts"):
			fmt.Fprintf(w, `{"artifacts":[{"id":9,"name":%q,"size_in_bytes":11}]}`, run.keeps)
		default:
			json.NewEncoder(w).Encode(one(run))
			run.looks--
		}
	}
	return b, asked
}

func TestGitHubBuild(t *testing.T) {
	const file = "App-1.2.0.txt"
	for _, tt := range []struct {
		what    string
		started *pretendRun
		runs    []*pretendRun
		end     string
		asked   string
	}{
		{"one that passed", nil, []*pretendRun{{1, "push", "success", 0, file}}, "passed", ""},
		{"one that is going", nil, []*pretendRun{{1, "push", "success", 3, file}}, "passed", ""},
		{"none", &pretendRun{5, "workflow_dispatch", "success", 2, file}, nil, "passed", "start"},
		{"one that failed", &pretendRun{5, "workflow_dispatch", "success", 2, file}, []*pretendRun{{1, "push", "failure", 0, file}}, "passed", "start"},
		{"one for a pull request", &pretendRun{5, "workflow_dispatch", "success", 2, file}, []*pretendRun{{1, "pull_request", "success", 0, file}}, "passed", "start"},
		{"one for another system", &pretendRun{5, "workflow_dispatch", "success", 2, file}, []*pretendRun{{1, "push", "success", 2, "Other.txt"}}, "passed", "start"},
		{"it fails", &pretendRun{5, "workflow_dispatch", "failure", 2, file}, nil, "failed", "start"},
		{"it keeps something else", &pretendRun{5, "workflow_dispatch", "success", 2, "Other.txt"}, nil, "failed", "start"},
		{"it never begins", nil, nil, "failed", "start"},
	} {
		t.Run(tt.what, func(t *testing.T) {
			b, asked := gitHubRig(t, tt.started, tt.runs...)
			if err := b.s.BuildOnGitHub(t.Context(), b.path, b.repo, 3, b.s.system()); err != nil {
				t.Fatal(err)
			}
			state := b.wait(tt.end)
			if got := strings.Join(*asked, " "); got != tt.asked || !state.GitHub {
				t.Error(got, state)
			}
			want := ""
			if tt.end == "passed" {
				want = file + "=from GitHub"
			}
			if got := strings.Join(b.sent, " "); got != want {
				t.Error(got, state.Error)
			}
			if len(allowedBuilds()) != 0 {
				t.Error("allowed commands on this computer")
			}
		})
	}
}

func TestStopGitHubBuild(t *testing.T) {
	b, asked := gitHubRig(t, &pretendRun{5, "workflow_dispatch", "success", 1 << 30, "App-1.2.0.txt"})
	machineWait = 50 * time.Millisecond
	defer func() { machineWait = 5 * time.Minute }()
	if err := b.s.BuildOnGitHub(t.Context(), b.path, b.repo, 3, b.s.system()); err != nil {
		t.Fatal(err)
	}
	b.s.mu.Lock()
	busy := b.s.occupied()
	b.s.mu.Unlock()
	if busy {
		t.Error("this computer has nothing to do")
	}
	for range 200 {
		b.mu.Lock()
		said := strings.Join(b.output, "\n")
		b.mu.Unlock()
		if strings.Contains(said, "no machine free yet") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	b.s.StopBuild(b.s.system())
	b.wait("stopped")
	if got := strings.Join(*asked, " "); got != "start cancel" || !strings.Contains(strings.Join(b.output, "\n"), "no machine free yet") {
		t.Error(got, b.output)
	}
}
