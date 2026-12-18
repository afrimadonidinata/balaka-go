package web

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
)

func (s *Server) invoiceRedirect(w http.ResponseWriter, r *http.Request, num, problem, message string) {
	s.billingRedirect(w, r, "invoices", num, problem, message)
}
func (s *Server) setBillingFlash(r *http.Request, path, num, problem, message string) {
	sid := cookie(r, "sid")
	s.mu.Lock()
	if u, ok := s.sessions[sid]; ok {
		u.invoiceNum, u.invoiceError, u.invoiceMessage = path+"/"+num, problem, message
		if num == "" && path == "invoices" {
			u.invoiceNum = ""
		}
		s.sessions[sid] = u
	}
	s.mu.Unlock()
}
func (s *Server) billingRedirect(w http.ResponseWriter, r *http.Request, path, num, problem, message string) {
	s.setBillingFlash(r, path, num, problem, message)
	if num == "" {
		redirect(w, r, "/"+path)
		return
	}
	redirect(w, r, "/"+path+"/"+url.PathEscape(num))
}

func (s *Server) invoiceAction(w http.ResponseWriter, r *http.Request, roles []string, user, task string) {
	num, action, _ := strings.Cut(task, "/")
	if action == "print" {
		r.SetPathValue("invoiceNumber", num)
		s.printInvoice(w, r, roles)
		return
	}
	perm := map[string]string{"pay": "INVOICE_MARK_PAID", "mark-paid": "INVOICE_MARK_PAID", "edit": "INVOICE_EDIT", "cancel": "INVOICE_EDIT", "delete": "INVOICE_EDIT", "send": "INVOICE_SEND"}[action]
	if perm == "" {
		s.fail(w, 404)
		return
	}
	if !security.Can(roles, perm) {
		s.fail(w, 403)
		return
	}
	if r.Method == "GET" {
		if action != "pay" && action != "edit" {
			s.fail(w, 405)
			return
		}
		if action == "edit" {
			s.serviceInvoice(w, r, roles, num)
			return
		}
		inv, err := findInvoice(r.Context(), s.db, num, true)
		if errors.Is(err, pgx.ErrNoRows) {
			s.fail(w, 404)
			return
		}
		if err != nil {
			s.fail(w, 500)
			return
		}
		if action == "pay" && !invoicePayable(inv.Status) {
			s.invoiceRedirect(w, r, num, "Hanya invoice terkirim, jatuh tempo, atau sebagian yang dapat dibayar", "")
			return
		}
		s.billingDetail(w, r, roles, "invoices", num)
		return
	}
	ctx := r.Context()
	message := map[string]string{"send": "Invoice berhasil dikirim", "cancel": "Invoice dibatalkan", "mark-paid": "Invoice ditandai sudah dibayar"}[action]
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if action == "edit" {
			tag, err := tx.Exec(ctx, "UPDATE invoices SET notes=$2 WHERE invoice_number=$1 AND status='DRAFT'", num, r.PostForm.Get("notes"))
			if err == nil && tag.RowsAffected() != 1 {
				return conflict
			}
			return err
		}
		return changeInvoice(ctx, tx, num, action, user, "")
	})
	var rule invoiceRule
	if errors.As(err, &rule) {
		s.invoiceRedirect(w, r, num, rule.Error(), "")
		return
	}
	if errors.Is(err, pgx.ErrNoRows) {
		s.fail(w, 404)
		return
	}
	if err != nil {
		s.fail(w, 409)
		return
	}
	if action == "delete" {
		s.invoiceRedirect(w, r, "", "", "Invoice berhasil dihapus")
		return
	}
	s.invoiceRedirect(w, r, num, "", message)
}
