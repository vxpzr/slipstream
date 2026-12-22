package github

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/vxpzr/slipstream/internal/git"
)

func TestForkWaitsUntilItIsReady(t *testing.T) {
	asked, waits := 0, 0
	c := signedIn(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /repos/them/app/forks":
			w.WriteHeader(http.StatusAccepted)
			fmt.Fprint(w, `{"name":"app-1","owner":{"login":"sam"}}`)
		case "GET /repos/sam/app-1/branches":
			if asked++; asked == 1 {
				w.WriteHeader(http.StatusNotFound)
				fmt.Fprint(w, `{"message":"Not Found"}`)
			} else if asked == 2 {
				fmt.Fprint(w, `[]`)
			} else {
				fmt.Fprint(w, `[{"name":"main"}]`)
			}
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
	})
	c.wait = func(context.Context, time.Duration) error { waits++; return nil }
	fork, err := c.Fork(t.Context(), git.Slug{Owner: "them", Name: "app"})
	if err != nil || *fork != (git.Slug{Owner: "sam", Name: "app-1"}) || waits != 2 {
		t.Fatalf("%v %v after %d waits", fork, err, waits)
	}
}

func TestParent(t *testing.T) {
	c := signedIn(t, reply(`{"parent":{"name":"app","owner":{"login":"them"}}}`))
	if p, err := c.Parent(t.Context(), git.Slug{Owner: "sam", Name: "app"}); err != nil || p.Owner != "them" {
		t.Fatalf("%v %v", p, err)
	}
	c = signedIn(t, reply(`{}`))
	if p, err := c.Parent(t.Context(), git.Slug{Owner: "sam", Name: "app"}); err != nil || p != nil {
		t.Fatalf("%v %v", p, err)
	}
}

func TestNewRepo(t *testing.T) {
	var got []string
	c := signedIn(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			fmt.Fprint(w, `[{"login":"club"}]`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.URL.Path+" "+string(body))
		if strings.Contains(string(body), "taken") {
			w.WriteHeader(422)
			fmt.Fprint(w, `{"message":"Repository creation failed.","errors":[{"message":"name already exists on this account"}]}`)
			return
		}
		fmt.Fprint(w, `{"name":"my-shop","owner":{"login":"me"}}`)
	})
	c.Store.(*memStore).creds.User.Login = "me"
	owners, err := c.Owners(t.Context())
	if err != nil || strings.Join(owners, " ") != "me club" {
		t.Errorf("%v %v", owners, err)
	}
	for _, owner := range owners {
		if s, err := c.NewRepo(t.Context(), owner, "my-shop", "Tea", true); err != nil || s.Name != "my-shop" {
			t.Errorf("%v %v", s, err)
		}
	}
	const sent = ` {"description":"Tea","name":"my-shop","private":true}`
	if strings.Join(got, "|") != "/user/repos"+sent+"|/orgs/club/repos"+sent {
		t.Errorf("%q", got)
	}
	if _, err := c.NewRepo(t.Context(), "me", "taken", "", false); err == nil || !strings.Contains(err.Error(), "already has a repository called taken") {
		t.Error(err)
	}
}
