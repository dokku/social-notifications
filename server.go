package main

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
	log "github.com/sirupsen/logrus"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

//go:embed web
var webFiles embed.FS

const (
	TabAccepted      = "accepted"
	TabFalsePositive = "false-positives"
	TabRejected      = "rejected"

	pageSize = 50
)

// Server is the web UI.
type Server struct {
	app       *App
	worker    *Worker
	templates map[string]*template.Template
	assets    string
}

// NewServer returns the handler of every page. All but the health check need
// the configured username and password.
func NewServer(app *App, worker *Worker) (http.Handler, error) {
	s := &Server{app: app, worker: worker, templates: map[string]*template.Template{}}

	static, err := fs.Sub(webFiles, "web/static")
	if err != nil {
		return nil, err
	}
	// assets are cached for a year under a path that changes with any of them
	hash := sha256.New()
	err = fs.WalkDir(static, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		body, err := fs.ReadFile(static, name)
		hash.Write([]byte(name))
		hash.Write(body)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.assets = "/assets/" + hex.EncodeToString(hash.Sum(nil))[:12] + "/"

	funcs := template.FuncMap{
		"asset": func(name string) string { return s.assets + name },
		"datetime": func(t *time.Time) string {
			if t == nil {
				return ""
			}
			return t.Local().Format("2 Jan 2006 15:04")
		},
		"join":    strings.Join,
		"service": s.serviceLabel,
	}
	for _, page := range []string{"mentions", "rules", "services", "error"} {
		s.templates[page], err = template.New("layout.html").Funcs(funcs).
			ParseFS(webFiles, "web/templates/layout.html", "web/templates/"+page+".html")
		if err != nil {
			return nil, err
		}
	}

	pages := http.NewServeMux()
	pages.Handle("GET "+s.assets, cacheForever(http.StripPrefix(s.assets, http.FileServerFS(static))))
	pages.HandleFunc("GET /{$}", s.handle(s.listMentions))
	pages.HandleFunc("GET /mentions/{id}", s.handle(s.openMention))
	pages.HandleFunc("POST /mentions/{id}/false-positive", s.handle(s.markFalsePositive))
	pages.HandleFunc("POST /mentions/{id}/accept", s.handle(s.acceptMention))
	pages.HandleFunc("GET /rules", s.handle(s.listRules))
	pages.HandleFunc("POST /rules", s.handle(s.addRule))
	pages.HandleFunc("POST /rules/{id}/toggle", s.handle(s.toggleRule))
	pages.HandleFunc("POST /rules/{id}/delete", s.handle(s.deleteRule))
	pages.HandleFunc("GET /services", s.handle(s.listServices))
	pages.HandleFunc("POST /services/{name}/run", s.handle(s.runService))
	pages.HandleFunc("/", s.handle(func(http.ResponseWriter, *http.Request) error { return errNotFound }))

	root := http.NewServeMux()
	root.HandleFunc("GET /healthz", s.health)
	root.Handle("/", s.authenticate(http.NewCrossOriginProtection().Handler(pages)))
	return securityHeaders(root), nil
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; form-action 'self'; "+
			"frame-ancestors 'none'; base-uri 'none'; object-src 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func cacheForever(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) authenticate(next http.Handler) http.Handler {
	// hashes have one length, so the comparison doesn't reveal the real one
	same := func(a string, b string) int {
		hashA, hashB := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
		return subtle.ConstantTimeCompare(hashA[:], hashB[:])
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		username, password, ok := r.BasicAuth()
		valid := same(username, s.app.Config.WebUsername) & same(password, s.app.Config.WebPassword)
		if !ok || valid != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="social-notifications", charset="UTF-8"`)
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	sqlDB, err := s.app.DB.DB()
	if err == nil {
		err = sqlDB.PingContext(r.Context())
	}
	if err != nil {
		http.Error(w, "database unavailable", http.StatusServiceUnavailable)
		return
	}
	fmt.Fprintln(w, "ok")
}

var errNotFound = errors.New("not found")

// badRequest is an error whose text is shown to the user.
type badRequest string

func (e badRequest) Error() string { return string(e) }

func (s *Server) handle(handler func(http.ResponseWriter, *http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		err := handler(w, r)
		if err == nil {
			return
		}

		status, message := http.StatusInternalServerError, "Something went wrong. The logs have the details."
		var invalid badRequest
		switch {
		case errors.As(err, &invalid):
			status, message = http.StatusBadRequest, invalid.Error()
		case errors.Is(err, errNotFound), errors.Is(err, gorm.ErrRecordNotFound):
			status, message = http.StatusNotFound, "This page doesn't exist."
		default:
			log.WithError(err).WithField("path", r.URL.Path).Error("error handling request")
		}
		if err := s.render(w, status, "error", "", map[string]any{"Message": message}); err != nil {
			log.WithError(err).Error("error rendering the error page")
		}
	}
}

func (s *Server) render(w http.ResponseWriter, status int, page string, nav string, data map[string]any) error {
	data["Nav"] = nav
	var body bytes.Buffer
	if err := s.templates[page].Execute(&body, data); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, err := body.WriteTo(w)
	return err
}

func (s *Server) serviceLabel(name string) string {
	if source, ok := s.app.source(name); ok {
		return source.Label
	}
	if name == "" {
		return "All services"
	}
	return name
}

// AcceptedByHand reports whether someone overruled the filters.
func (m Mention) AcceptedByHand() bool {
	rejected := false
	for _, result := range m.Trace {
		if result.Outcome == OutcomeAllow {
			return false
		}
		rejected = rejected || result.Outcome == OutcomeReject
	}
	return rejected && m.Status == StatusAccepted
}

// listState is the part of the mentions page that is kept in its URL.
type listState struct {
	Tab     string
	Service string
	Page    int
	Mention uint
}

func parseListState(query url.Values) listState {
	state := listState{Tab: TabAccepted, Service: query.Get("service"), Page: 1}
	if tab := query.Get("tab"); tab == TabFalsePositive || tab == TabRejected {
		state.Tab = tab
	}
	if page, err := strconv.Atoi(query.Get("page")); err == nil && page > 1 {
		state.Page = page
	}
	if id, err := strconv.ParseUint(query.Get("mention"), 10, 32); err == nil {
		state.Mention = uint(id)
	}
	return state
}

// Query is the state as a query string, with its question mark.
func (l listState) Query() string {
	query := url.Values{}
	if l.Tab != TabAccepted {
		query.Set("tab", l.Tab)
	}
	if l.Service != "" {
		query.Set("service", l.Service)
	}
	if l.Page > 1 {
		query.Set("page", strconv.Itoa(l.Page))
	}
	if l.Mention != 0 {
		query.Set("mention", strconv.FormatUint(uint64(l.Mention), 10))
	}
	if len(query) == 0 {
		return ""
	}
	return "?" + query.Encode()
}

func (l listState) URL() string { return "/" + l.Query() }

func (l listState) WithTab(tab string) listState {
	return listState{Tab: tab, Service: l.Service, Page: 1}
}
func (l listState) WithService(service string) listState {
	return listState{Tab: l.Tab, Service: service, Page: 1}
}
func (l listState) WithPage(page int) listState {
	return listState{Tab: l.Tab, Service: l.Service, Page: page}
}
func (l listState) WithMention(id uint) listState {
	l.Mention = id
	return l
}

// Heading names a mention that may have no title of its own.
func (m Mention) Heading() string {
	if strings.TrimSpace(m.Title) != "" {
		return m.Title
	}
	return "Item " + m.ExternalID
}

func (s *Server) listMentions(w http.ResponseWriter, r *http.Request) error {
	state := parseListState(r.URL.Query())

	query := s.app.DB.Model(&Mention{})
	switch state.Tab {
	case TabRejected:
		query = query.Where("status = ?", StatusRejected)
	case TabFalsePositive:
		query = query.Where("status = ? AND false_positive_at IS NOT NULL", StatusAccepted)
	default:
		query = query.Where("status = ? AND false_positive_at IS NULL", StatusAccepted)
	}
	if state.Service != "" {
		query = query.Where("service = ?", state.Service)
	}
	var mentions []Mention
	err := query.Order("found_at DESC, published_at DESC, id DESC").
		Limit(pageSize + 1).Offset((state.Page - 1) * pageSize).Find(&mentions).Error
	if err != nil {
		return err
	}
	hasNext := len(mentions) > pageSize
	mentions = mentions[:min(len(mentions), pageSize)]

	runs, err := s.lastRuns()
	if err != nil {
		return err
	}
	data := map[string]any{
		"State":    state,
		"Chosen":   state.Mention != 0,
		"Mentions": mentions,
		"HasNext":  hasNext,
		"Previous": state.Page - 1,
		"Next":     state.Page + 1,
		"Tabs": []map[string]string{
			{"Name": TabAccepted, "Label": "Accepted"},
			{"Name": TabFalsePositive, "Label": "False positives"},
			{"Name": TabRejected, "Label": "Rejected"},
		},
		"Services": s.app.Sources,
		"Runs":     runs,
	}
	if source, ok := s.app.source(state.Service); ok {
		data["Service"] = source
		data["ServiceState"] = s.worker.State(source.Name)
		data["ServiceMissing"] = s.app.missing(source)
	}

	// a chosen mention is shown even when it has moved to another tab
	selected := state.Mention
	if selected == 0 && len(mentions) > 0 {
		selected = mentions[0].ID
	}
	if selected != 0 {
		if err := s.mentionDetail(selected, data); err != nil {
			return err
		}
	}

	return s.render(w, http.StatusOK, "mentions", "mentions", data)
}

func (s *Server) mentionDetail(id uint, data map[string]any) error {
	var mention Mention
	if err := s.app.DB.First(&mention, id).Error; err != nil {
		return err
	}

	var added []Rule
	if err := s.app.DB.Where("mention_id = ?", id).Order("id").Find(&added).Error; err != nil {
		return err
	}

	var rejectedBy []Rule
	if ids := rejectingRules(mention); mention.Status == StatusRejected && len(ids) > 0 {
		if err := s.app.DB.Where("enabled AND id IN ?", ids).Order("id").Find(&rejectedBy).Error; err != nil {
			return err
		}
	}

	data["Mention"] = mention
	data["Added"] = added
	data["RejectedBy"] = rejectedBy
	return nil
}

func rejectingRules(mention Mention) []uint {
	var ids []uint
	for _, result := range mention.Trace {
		if result.Outcome == OutcomeReject {
			ids = append(ids, result.RuleIDs...)
		}
	}
	return ids
}

func pathID(r *http.Request) (uint, error) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 32)
	if err != nil {
		return 0, errNotFound
	}
	return uint(id), nil
}

func (s *Server) mention(r *http.Request) (Mention, error) {
	var mention Mention
	id, err := pathID(r)
	if err != nil {
		return mention, err
	}
	return mention, s.app.DB.First(&mention, id).Error
}

// openMention is where Slack messages link to.
func (s *Server) openMention(w http.ResponseWriter, r *http.Request) error {
	mention, err := s.mention(r)
	if err != nil {
		return err
	}

	state := listState{Tab: TabAccepted, Page: 1, Mention: mention.ID}
	if mention.Status == StatusRejected {
		state.Tab = TabRejected
	} else if mention.FalsePositiveAt != nil {
		state.Tab = TabFalsePositive
	}
	http.Redirect(w, r, state.URL(), http.StatusSeeOther)
	return nil
}

func (s *Server) markFalsePositive(w http.ResponseWriter, r *http.Request) error {
	mention, err := s.mention(r)
	if err != nil {
		return err
	}

	var markedAt *time.Time
	if r.FormValue("undo") == "" {
		markedAt = utc(time.Now())
	}
	err = s.app.DB.Model(&Mention{}).Where("id = ? AND status = ?", mention.ID, StatusAccepted).
		Update("false_positive_at", markedAt).Error
	if err != nil {
		return err
	}

	http.Redirect(w, r, parseListState(r.URL.Query()).WithMention(mention.ID).URL(), http.StatusSeeOther)
	return nil
}

func (s *Server) acceptMention(w http.ResponseWriter, r *http.Request) error {
	mention, err := s.mention(r)
	if err != nil {
		return err
	}
	if err := r.ParseForm(); err != nil {
		return badRequest("The form couldn't be read.")
	}

	err = s.app.DB.Transaction(func(tx *gorm.DB) error {
		notifyState := NotifySkipped
		if s.app.Config.NotifySlack {
			notifyState = NotifyPending
		}
		err := tx.Model(&Mention{}).Where("id = ? AND status = ?", mention.ID, StatusRejected).
			Updates(map[string]any{"status": StatusAccepted, "notify_state": notifyState}).Error
		if err != nil {
			return err
		}

		// only rules that rejected this mention can be disabled here
		if disable := r.PostForm["disable_rule"]; len(disable) > 0 {
			return tx.Model(&Rule{}).Where("id IN ? AND id IN ?", disable, rejectingRules(mention)).
				Update("enabled", false).Error
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.worker.Notify()

	http.Redirect(w, r, parseListState(r.URL.Query()).WithMention(mention.ID).URL(), http.StatusSeeOther)
	return nil
}

func (s *Server) listRules(w http.ResponseWriter, r *http.Request) error {
	var rules []Rule
	if err := s.app.DB.Order("service, action, kind, value").Find(&rules).Error; err != nil {
		return err
	}
	return s.render(w, http.StatusOK, "rules", "rules", map[string]any{"Rules": rules, "Services": s.app.Sources})
}

func (s *Server) addRule(w http.ResponseWriter, r *http.Request) error {
	rule := Rule{
		Service: r.PostFormValue("service"),
		Action:  r.PostFormValue("action"),
		Kind:    r.PostFormValue("kind"),
		Value:   strings.ToLower(strings.TrimSpace(r.PostFormValue("value"))),
		Enabled: true,
	}
	if rule.Kind == KindAuthor {
		rule.Value = strings.TrimPrefix(rule.Value, "@")
	}
	if _, ok := s.app.source(rule.Service); !ok && rule.Service != "" {
		return badRequest("Unknown service.")
	}
	if rule.Action != ActionIgnore && rule.Action != ActionAllow {
		return badRequest("Unknown action.")
	}
	if rule.Kind != KindWord && rule.Kind != KindLanguage && rule.Kind != KindAuthor {
		return badRequest("Unknown kind of rule.")
	}
	if rule.Value == "" {
		return badRequest("A rule needs a value.")
	}

	target := "/rules"
	if state := parseListState(r.URL.Query()); state.Mention != 0 {
		rule.MentionID = &state.Mention
		target = state.URL()
	}

	// adding a rule that exists turns it back on
	err := s.app.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "service"}, {Name: "action"}, {Name: "kind"}, {Name: "value"}},
		DoUpdates: clause.AssignmentColumns([]string{"enabled", "mention_id"}),
	}).Create(&rule).Error
	if err != nil {
		return err
	}

	http.Redirect(w, r, target, http.StatusSeeOther)
	return nil
}

func (s *Server) toggleRule(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.app.DB.Model(&Rule{}).Where("id = ?", id).Update("enabled", r.PostFormValue("enabled") != "").Error; err != nil {
		return err
	}
	http.Redirect(w, r, "/rules", http.StatusSeeOther)
	return nil
}

func (s *Server) deleteRule(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := s.app.DB.Delete(&Rule{}, id).Error; err != nil {
		return err
	}
	http.Redirect(w, r, "/rules", http.StatusSeeOther)
	return nil
}

// lastRuns returns the latest run of each service that has one.
func (s *Server) lastRuns() (map[string]ServiceRun, error) {
	var runs []ServiceRun
	latest := s.app.DB.Model(&ServiceRun{}).Select("MAX(id)").Group("service")
	if err := s.app.DB.Where("id IN (?)", latest).Find(&runs).Error; err != nil {
		return nil, err
	}

	byService := map[string]ServiceRun{}
	for _, run := range runs {
		byService[run.Service] = run
	}
	return byService, nil
}

type serviceRow struct {
	Source  Source
	Run     *ServiceRun
	State   string
	Missing string
	Next    *time.Time
}

func (s *Server) listServices(w http.ResponseWriter, r *http.Request) error {
	runs, err := s.lastRuns()
	if err != nil {
		return err
	}

	var rows []serviceRow
	for _, source := range s.app.Sources {
		row := serviceRow{Source: source, State: s.worker.State(source.Name), Missing: s.app.missing(source)}
		if run, ok := runs[source.Name]; ok {
			row.Run = &run
		}
		schedule, err := cron.ParseStandard(source.Schedule)
		if err != nil {
			return err
		}
		next := schedule.Next(time.Now())
		row.Next = &next
		rows = append(rows, row)
	}
	return s.render(w, http.StatusOK, "services", "services", map[string]any{"Rows": rows})
}

func (s *Server) runService(w http.ResponseWriter, r *http.Request) error {
	source, ok := s.app.source(r.PathValue("name"))
	if !ok {
		return errNotFound
	}
	s.worker.RunService(source, TriggerManual)

	target := "/services"
	if r.URL.Query().Has("service") {
		target = parseListState(r.URL.Query()).URL()
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
	return nil
}
