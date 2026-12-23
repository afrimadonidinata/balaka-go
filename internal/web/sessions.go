package web

import (
	"net/http"
	"sort"
	"strings"
	"time"
)

func sensitivePath(path string) bool {
	for _, root := range []string{"/account/password", "/settings/mfa", "/settings/devices", "/settings/identities", "/settings/security", "/settings/api-clients", "/settings/data-subjects", "/device", "/users"} {
		if path == root || strings.HasPrefix(path, root+"/") {
			return true
		}
	}
	return false
}

type deviceView struct {
	ID, Agent, Since, Until     string
	Current, Active, Remembered bool
}

func deviceTime(t time.Time) string { return t.UTC().Format("02 Jan 2006 15:04:05 UTC") }

func (s *Server) sessionPage(w http.ResponseWriter, r *http.Request, u session) {
	if r.Method == http.MethodPost {
		s.revokeSession(w, r, u)
		return
	}
	var devices []deviceView
	active := map[string]bool{}
	s.mu.Lock()
	for _, other := range s.sessions {
		if other.id != u.id || other.stamp != u.stamp || !time.Now().Before(other.until) {
			continue
		}
		if other.device != "" {
			active[other.device] = true
			continue
		}
		devices = append(devices, deviceView{ID: other.publicID, Agent: other.agent, Since: deviceTime(other.started), Until: deviceTime(other.until), Current: u.publicID == other.publicID, Active: true})
	}
	s.mu.Unlock()
	if s.cfg.Remember.Enabled {
		rows, err := s.db.Query(r.Context(), `SELECT id::text,agent,used_at,expires_at FROM balaka_remember WHERE user_id=$1 AND stamp=$2 AND expires_at>now()`, u.id, u.stamp)
		if err != nil {
			s.fail(w, 500)
			return
		}
		defer rows.Close()
		for rows.Next() {
			var d deviceView
			var used, end time.Time
			if rows.Scan(&d.ID, &d.Agent, &used, &end) != nil {
				s.fail(w, 500)
				return
			}
			d.Remembered = true
			d.Current = d.ID == u.device
			d.Active = active[d.ID]
			d.Since = deviceTime(used)
			d.Until = deviceTime(end)
			devices = append(devices, d)
		}
		if rows.Err() != nil {
			s.fail(w, 500)
			return
		}
	}
	sort.Slice(devices, func(i, j int) bool {
		if devices[i].Current != devices[j].Current {
			return devices[i].Current
		}
		return devices[i].ID < devices[j].ID
	})
	s.accountPage(w, r, "sessions", obj{"Devices": devices, "Restored": u.restored}, 200)
}

func (s *Server) revokeSession(w http.ResponseWriter, r *http.Request, u session) {
	target := r.PostForm.Get("device")
	if target == "" {
		s.fail(w, 400)
		return
	}
	current := target == u.publicID || target == u.device
	if !current && u.restored {
		redirect(w, r, "/login?reauth")
		return
	}
	found := false
	if s.cfg.Remember.Enabled {
		result, err := s.db.Exec(r.Context(), `DELETE FROM balaka_remember WHERE user_id=$1 AND id::text=$2`, u.id, target)
		if err != nil {
			s.fail(w, 503)
			return
		}
		found = result.RowsAffected() > 0
	}
	s.mu.Lock()
	for sid, other := range s.sessions {
		if other.id == u.id && (other.device == target || (other.device == "" && other.publicID == target)) {
			delete(s.sessions, sid)
			found = true
		}
	}
	s.mu.Unlock()
	if !found {
		s.fail(w, 404)
		return
	}
	if current {
		s.cookie(w, r, "sid", "", -1)
		setRemember(w, "", -1)
		redirect(w, r, "/login?logout")
		return
	}
	redirect(w, r, "/settings/sessions")
}
