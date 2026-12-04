package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

type testServer struct {
	t       *testing.T
	app     *App
	fake    *fakeHTTP
	worker  *Worker
	handler http.Handler
}

func newTestServer(t *testing.T) *testServer {
	t.Helper()
	app, fake := newTestApp(t)
	worker := NewWorker(app)
	handler, err := NewServer(app, worker)
	if err != nil {
		t.Fatal(err)
	}
	return &testServer{t: t, app: app, fake: fake, worker: worker, handler: handler}
}

func (s *testServer) request(method string, target string, form url.Values, change func(*http.Request)) *httptest.ResponseRecorder {
	s.t.Helper()
	request := httptest.NewRequest(method, target, strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.SetBasicAuth("user", "secret")
	if change != nil {
		change(request)
	}
	response := httptest.NewRecorder()
	s.handler.ServeHTTP(response, request)
	return response
}

func (s *testServer) get(target string) string {
	s.t.Helper()
	response := s.request("GET", target, nil, nil)
	if response.Code != http.StatusOK {
		s.t.Fatalf("GET %s answered %d: %s", target, response.Code, response.Body)
	}
	return response.Body.String()
}

func (s *testServer) post(target string, form url.Values) string {
	s.t.Helper()
	response := s.request("POST", target, form, nil)
	if response.Code != http.StatusSeeOther {
		s.t.Fatalf("POST %s answered %d: %s", target, response.Code, response.Body)
	}
	return response.Header().Get("Location")
}

func (s *testServer) find(name string, candidates ...Candidate) {
	s.t.Helper()
	if _, err := s.app.Run(context.Background(), staticSource(name, nil, candidates...), TriggerCommand); err != nil {
		s.t.Fatal(err)
	}
}

func TestEverythingButTheHealthCheckNeedsAuth(t *testing.T) {
	s := newTestServer(t)
	asset := regexp.MustCompile(`/assets/[^"]+theme\.css`).FindString(s.get("/"))
	for _, target := range []string{"/", "/mentions/1", "/rules", "/services", "/missing", asset} {
		for _, change := range []func(*http.Request){
			func(r *http.Request) { r.Header.Del("Authorization") },
			func(r *http.Request) { r.SetBasicAuth("user", "wrong") },
			func(r *http.Request) { r.SetBasicAuth("wrong", "secret") },
		} {
			if response := s.request("GET", target, nil, change); response.Code != http.StatusUnauthorized {
				t.Errorf("%s answered %d", target, response.Code)
			}
		}
	}

	response := s.request("GET", "/healthz", nil, func(r *http.Request) { r.Header.Del("Authorization") })
	if response.Code != http.StatusOK {
		t.Errorf("the health check answered %d", response.Code)
	}
	if css := s.get(asset); !strings.Contains(css, "--tide-accent") {
		t.Error("the theme isn't served")
	}
}

func TestCrossOriginPostsAreRefused(t *testing.T) {
	s := newTestServer(t)
	response := s.request("POST", "/rules", url.Values{"value": {"x"}}, func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") })
	if response.Code != http.StatusForbidden {
		t.Errorf("got %d", response.Code)
	}
}

func TestPagesFollowTheContentSecurityPolicy(t *testing.T) {
	s := newTestServer(t)
	s.find("twitter", candidate("1", "dokku"), candidate("2", "sushi"))
	s.post("/mentions/1/false-positive", nil)
	inline := regexp.MustCompile(`(?i)\sstyle=|<style|\son[a-z]+=|<script>`)
	for _, target := range []string{"/", "/?tab=false-positives", "/?tab=rejected", "/?service=twitter", "/?service=medium&page=3", "/rules", "/services"} {
		if found := inline.FindString(s.get(target)); found != "" {
			t.Errorf("%s has inline %q", target, found)
		}
	}
	if response := s.request("GET", "/mentions/99", nil, nil); response.Code != http.StatusNotFound {
		t.Errorf("a missing mention answered %d", response.Code)
	}
}

func TestUntrustedTextIsEscaped(t *testing.T) {
	s := newTestServer(t)
	c := candidate("1", "<script>alert(1)</script>")
	c.URL = "javascript:alert(1)"
	s.find("reddit", c)
	page := s.get("/")
	if strings.Contains(page, "<script>alert") || strings.Contains(page, `"javascript:`) {
		t.Error("the page holds untrusted markup")
	}
}

func TestFalsePositiveAndItsRule(t *testing.T) {
	s := newTestServer(t)
	c := candidate("1", "a dog called dokku")
	c.Author = "Owner"
	s.find("reddit", c)

	location := s.post("/mentions/1/false-positive?service=reddit", nil)
	if location != "/?mention=1&service=reddit" {
		t.Errorf("redirected to %s", location)
	}
	if page := s.get(location); !strings.Contains(page, "Undo false positive") || !strings.Contains(page, "Nothing here.") {
		t.Error("the mention should be marked and gone from the accepted list")
	}

	location = s.post("/rules"+strings.TrimPrefix(location, "/"), url.Values{
		"action": {"ignore"}, "kind": {"author"}, "value": {"@Owner"}, "service": {"reddit"},
	})
	if page := s.get(location); !strings.Contains(page, "Added: ignore the author") {
		t.Error("the mention should list its rule")
	}
	c.ExternalID = "2"
	s.find("reddit", c)
	if mention := mentionByID(t, s.app, "2"); mention.Status != StatusRejected {
		t.Error("the rule wasn't applied")
	}

	s.post("/mentions/1/false-positive", url.Values{"undo": {"1"}})
	if mention := mentionByID(t, s.app, "1"); mention.FalsePositiveAt != nil {
		t.Error("the mark wasn't undone")
	}
}

func TestAcceptRejectedMention(t *testing.T) {
	for _, notify := range []bool{true, false} {
		t.Run(fmt.Sprintf("slack %v", notify), func(t *testing.T) {
			s := newTestServer(t)
			s.app.Config.NotifySlack = notify
			s.find("twitter", candidate("1", "dokku sushi"))
			page := s.get("/?tab=rejected")
			field := regexp.MustCompile(`name="disable_rule" value="(\d+)"`).FindStringSubmatch(page)
			if field == nil {
				t.Fatal("the rule that rejected the mention can't be disabled")
			}

			var other Rule
			s.app.DB.First(&other, "value = ?", "movie")
			s.post("/mentions/1/accept", url.Values{"disable_rule": {field[1], fmt.Sprint(other.ID)}})
			ctx, cancel := context.WithCancel(context.Background())
			s.worker.do(ctx, <-s.worker.jobs)
			cancel()

			want := 0
			if notify {
				want = 1
			}
			if posts := s.fake.sent(); len(posts) != want {
				t.Errorf("got %d notifications", len(posts))
			}
			if mention := mentionByID(t, s.app, "1"); mention.Status != StatusAccepted {
				t.Error("the mention wasn't accepted")
			}
			if !strings.Contains(s.get("/?mention=1"), "Why this was rejected before it was accepted") {
				t.Error("the page should still say why it was rejected")
			}
			var disabled []Rule
			s.app.DB.Find(&disabled, "enabled = ?", false)
			if len(disabled) != 1 || disabled[0].Value != "sushi" {
				t.Errorf("unexpected disabled rules %+v", disabled)
			}
		})
	}
}

func TestSlackLinkOpensTheRightTab(t *testing.T) {
	s := newTestServer(t)
	s.find("twitter", candidate("1", "dokku"), candidate("2", "sushi"))
	for target, want := range map[string]string{"/mentions/1": "/?mention=1", "/mentions/2": "/?mention=2&tab=rejected"} {
		if got := s.request("GET", target, nil, nil).Header().Get("Location"); got != want {
			t.Errorf("%s redirected to %s", target, got)
		}
	}
}

func TestRules(t *testing.T) {
	s := newTestServer(t)
	form := url.Values{"action": {"ignore"}, "kind": {"word"}, "value": {" Dog "}, "service": {""}}
	s.post("/rules", form)
	var rule Rule
	if err := s.app.DB.First(&rule, "value = ?", "dog").Error; err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/rules/%d", rule.ID)

	s.post(path+"/toggle", nil)
	s.app.DB.First(&rule, rule.ID)
	if rule.Enabled {
		t.Error("the rule wasn't disabled")
	}
	s.post("/rules", form)
	s.app.DB.First(&rule, rule.ID)
	if !rule.Enabled {
		t.Error("adding the rule again should enable it")
	}
	s.post(path+"/delete", nil)
	if err := s.app.DB.First(&Rule{}, rule.ID).Error; err == nil {
		t.Error("the rule wasn't deleted")
	}

	for field, value := range map[string]string{"action": "x", "kind": "x", "value": " ", "service": "x"} {
		invalid := url.Values{"action": {"ignore"}, "kind": {"word"}, "value": {"dog"}, "service": {""}}
		invalid.Set(field, value)
		if response := s.request("POST", "/rules", invalid, nil); response.Code != http.StatusBadRequest {
			t.Errorf("an invalid %s answered %d", field, response.Code)
		}
	}
}

func TestRunNow(t *testing.T) {
	s := newTestServer(t)
	if location := s.post("/services/reddit/run", nil); location != "/services" {
		t.Errorf("redirected to %s", location)
	}
	if s.worker.State("reddit") != "queued" || !strings.Contains(s.get("/services"), "queued") {
		t.Error("the service wasn't queued")
	}
	if response := s.request("POST", "/services/missing/run", nil, nil); response.Code != http.StatusNotFound {
		t.Errorf("an unknown service answered %d", response.Code)
	}
}

func TestPaging(t *testing.T) {
	s := newTestServer(t)
	var candidates []Candidate
	for i := range pageSize + 1 {
		candidates = append(candidates, candidate(fmt.Sprint(i), "dokku"))
	}
	s.find("reddit", candidates...)
	if page := s.get("/"); !strings.Contains(page, `href="/?page=2"`) || strings.Contains(page, "Newer") {
		t.Error("the first page should only link to the next one")
	}
	if page := s.get("/?page=2"); !strings.Contains(page, "Newer") || strings.Contains(page, "Older") {
		t.Error("the last page should only link to the one before")
	}
}
