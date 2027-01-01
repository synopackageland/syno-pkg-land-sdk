package idgateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"github.com/synopackageland/syno-pkg-land-sdk/serverlog"
)

// ServerLogConfig declares the detail categories of a container App, whose
// processes follow the state in Dir (mounted read-only into its services)
// while the DSM-origin settings.cgi, as the package account, switches them.
// The CLI writes it from the manifest's server_log.categories.
type ServerLogConfig struct {
	// Dir holds detail.json: /var/packages/<package>/target/compose/serverlog.
	Dir        string              `json:"dir"`
	Categories []ServerLogCategory `json:"categories"`
}

// ServerLogCategory is one checkbox, as serverlog.Category.
type ServerLogCategory struct {
	ID          string            `json:"id"`
	Label       map[string]string `json:"label,omitempty"`
	Description map[string]string `json:"description,omitempty"`
}

var (
	serverLogID     = regexp.MustCompile(`^[a-z][a-z0-9_]{0,23}$`)
	serverLogLocale = map[string]bool{"en": true, "zh-TW": true, "zh-CN": true, "ja": true, "ko": true, "de": true, "fr": true, "es": true, "it": true}
	serverLogStd    = map[string]bool{serverlog.Debug: true, serverlog.Performance: true, serverlog.Database: true, serverlog.Outbound: true, serverlog.AI: true}
)

func (s *ServerLogConfig) validate(pkg string) error {
	if s == nil {
		return nil
	}
	if s.Dir != "/var/packages/"+pkg+"/target/compose/serverlog" {
		return errors.New("server_log.dir must be /var/packages/<package>/target/compose/serverlog")
	}
	if len(s.Categories) == 0 || len(s.Categories) > serverlog.MaxCategories {
		return fmt.Errorf("server_log needs 1-%d categories", serverlog.MaxCategories)
	}
	seen := map[string]bool{}
	for _, c := range s.Categories {
		if !serverLogID.MatchString(c.ID) || seen[c.ID] {
			return fmt.Errorf("server_log category id %q is invalid or repeated", c.ID)
		}
		seen[c.ID] = true
		if !serverLogStd[c.ID] && c.Label["en"] == "" {
			return fmt.Errorf("server_log category %s needs an en label", c.ID)
		}
		for locale, label := range c.Label {
			if !serverLogLocale[locale] || label == "" || len(label) > 64 {
				return fmt.Errorf("server_log category %s has an invalid label", c.ID)
			}
		}
		for locale, description := range c.Description {
			if !serverLogLocale[locale] || description == "" || len(description) > 160 {
				return fmt.Errorf("server_log category %s has an invalid description", c.ID)
			}
		}
	}
	return nil
}

// serverLogDetails declares the categories and follows the state in Dir.
func (c Config) serverLogDetails() (*serverlog.Details, error) {
	categories := make([]serverlog.Category, 0, len(c.ServerLog.Categories))
	for _, x := range c.ServerLog.Categories {
		categories = append(categories, serverlog.Category{ID: x.ID, Label: x.Label, Description: x.Description})
	}
	d := serverlog.Declare(categories...)
	// Before Open: a switch-off Open or the daemon's watch makes is audited too.
	stateDir := c.StateDir
	d.SetAudit(func(_ context.Context, a serverlog.Audit) error { return writeServerLogAudit(stateDir, a) })
	if err := d.Open(c.ServerLog.Dir); err != nil {
		return nil, err
	}
	return d, nil
}

// switchServerLogOff switches the categories off when the gateway daemon
// (the container App's long-running package process) starts, as Restarted.
func (c Config) switchServerLogOff() {
	if c.ServerLog == nil {
		return
	}
	if d, err := c.serverLogDetails(); err == nil {
		_ = d.Restarted()
	}
}

// serverLogAudit is the file each change is recorded in: private, in the
// gateway's state directory, at most serverLogAuditMax bytes and one
// previous file.
const (
	serverLogAuditFile = "serverlog-audit.log"
	serverLogAuditMax  = 256 << 10
)

// writeServerLogAudit appends one line for a change to the private audit
// file: time, on or off, categories, until, reason and the administrator.
func writeServerLogAudit(stateDir string, a serverlog.Audit) error {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(stateDir, serverLogAuditFile)
	if st, err := os.Lstat(path); err == nil {
		if !st.Mode().IsRegular() {
			return errors.New("audit log is not a regular file")
		}
		if st.Size() > serverLogAuditMax {
			if err := os.Rename(path, path+".1"); err != nil {
				return err
			}
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	line := a.At.UTC().Format("2006-01-02T15:04:05.000Z") + " INFO detail"
	if len(a.Categories) == 0 {
		line += " event=off"
	} else {
		line += " event=on cats=" + strings.Join(a.Categories, ",") + " until=" + a.Until.UTC().Format("2006-01-02T15:04:05Z")
	}
	line += " reason=" + a.Reason
	if a.User != "" {
		// An account name may hold a space or a backslash; an audit line keeps it, quoted.
		by := a.User
		if !serverlog.Token(by) {
			by = strconv.Quote(by)
		}
		line += " by=" + by
	}
	_, err = f.WriteString(line + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// setServerLog switches exactly ids on (none: all off) for the verified
// administrator user; the hook of serverLogDetails audits it first.
func (c Config) setServerLog(ctx context.Context, d *serverlog.Details, user string, ids []string) (serverlog.Status, error) {
	return d.Set(ctx, user, ids)
}

func (h *SettingsCGI) details() (*serverlog.Details, error) {
	if h.logDetails == nil {
		d, err := h.Config.serverLogDetails()
		if err != nil {
			return nil, err
		}
		h.logDetails = d
	}
	return h.logDetails, nil
}

// serveLogDetail answers log.detail.status and log.detail.set for the
// administrator the caller verified: the settings page, or with format=json
// the serverlog.Status of the SDK's administrator routes.
func (h *SettingsCGI) serveLogDetail(w http.ResponseWriter, r *http.Request, user, action, locale string, messages map[string]string, state ExternalState, projection ExternalProjection) {
	fail := func(status int, key string) { http.Error(w, messages[key], status) }
	d, err := h.details()
	if err != nil {
		fail(503, "external_unavailable")
		return
	}
	var status serverlog.Status
	switch action {
	case "log.detail.status":
		status = d.Status()
	case "log.detail.set":
		ids := r.PostForm["categories"]
		if len(ids) > serverlog.MaxCategories {
			fail(400, "external_invalid")
			return
		}
		status, err = h.Config.setServerLog(r.Context(), d, user, ids)
		switch {
		case errors.Is(err, serverlog.ErrAudit):
			fail(503, "log_audit_unavailable")
			return
		case errors.Is(err, serverlog.ErrUnknownCategory):
			fail(400, "external_invalid")
			return
		case err != nil:
			fail(503, "external_unavailable")
			return
		}
	default:
		fail(400, "external_invalid")
		return
	}
	if r.PostForm.Get("format") == "json" {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(status)
		return
	}
	h.page(w, r, locale, messages, state, projection)
}

// logDetailPage is the settings page's section: the checkboxes and the
// minutes left.
type logDetailPage struct {
	Categories []logDetailBox
	State      string
}

type logDetailBox struct {
	ID, Label, Description string
	On                     bool
}

func (h *SettingsCGI) logDetailPage(locale string, m map[string]string) *logDetailPage {
	if h.Config.ServerLog == nil {
		return nil
	}
	d, err := h.details()
	if err != nil {
		return nil
	}
	status := d.Status()
	page := &logDetailPage{State: m["log_all_off"]}
	any := false
	for _, c := range status.Categories {
		label, description := m["log_"+c.ID], m["log_"+c.ID+"_description"]
		if !c.Standard {
			label = localized(c.Label, locale)
		}
		if c.Description != nil {
			description = localized(c.Description, locale)
		}
		page.Categories = append(page.Categories, logDetailBox{ID: c.ID, Label: label, Description: description, On: c.On})
		any = any || c.On
	}
	if any {
		page.State = strings.ReplaceAll(m["log_remaining"], "{minutes}", strconv.FormatInt((status.RemainingSeconds+59)/60, 10))
	}
	return page
}

// localized is the text for the locale, else the en one.
func localized(text map[string]string, locale string) string {
	if v := text[locale]; v != "" {
		return v
	}
	return text["en"]
}
