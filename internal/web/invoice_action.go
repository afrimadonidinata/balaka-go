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
	sid := cookie(r, "sid")
	s.mu.Lock()
	if u, ok := s.sessions[sid]; ok {
		u.invoiceNum, u.invoiceError, u.invoiceMessage = num, problem, message
		s.sessions[sid] = u
	}
	s.mu.Unlock()
	if num == "" {
		redirect(w, r, "/invoices")
		return
	}
	redirect(w, r, "/invoices/"+url.PathEscape(num))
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
		var status string
		err := s.db.QueryRow(r.Context(), "SELECT status FROM invoices WHERE invoice_number=$1", num).Scan(&status)
		if errors.Is(err, pgx.ErrNoRows) {
			s.fail(w, 404)
			return
		}
		if err != nil {
			s.fail(w, 500)
			return
		}
		if action == "pay" && status != "SENT" && status != "OVERDUE" && status != "PARTIAL" {
			s.invoiceRedirect(w, r, num, "Hanya invoice terkirim, jatuh tempo, atau sebagian yang dapat dibayar", "")
			return
		}
		s.billingDetail(w, r, roles, "invoices", num)
		return
	}
	ctx := r.Context()
	var problem, message string
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var id, status string
		if err := tx.QueryRow(ctx, "SELECT id::text,status FROM invoices WHERE invoice_number=$1 FOR UPDATE", num).Scan(&id, &status); err != nil {
			return err
		}
		switch action {
		case "edit":
			if status != "DRAFT" {
				return conflict
			}
			_, err := tx.Exec(ctx, "UPDATE invoices SET notes=$2 WHERE id=$1", id, r.PostForm.Get("notes"))
			return err
		case "send":
			if status != "DRAFT" {
				problem = "Only draft invoices can be sent"
				return nil
			}
			if _, err := tx.Exec(ctx, "UPDATE invoices SET status='SENT',sent_at=now() WHERE id=$1", id); err != nil {
				return err
			}
			message = "Invoice berhasil dikirim"
			return billingDrafts(ctx, tx, "invoice", id, user)
		case "delete":
			if status != "DRAFT" && status != "CANCELLED" {
				problem = "Only draft or cancelled invoices can be deleted"
				return nil
			}
			_, err := tx.Exec(ctx, "DELETE FROM invoices WHERE id=$1", id)
			return err
		case "cancel":
			if status == "PAID" {
				problem = "Paid invoices cannot be cancelled"
				return nil
			}
			message = "Invoice dibatalkan"
			_, err := tx.Exec(ctx, "UPDATE invoices SET status='CANCELLED' WHERE id=$1", id)
			return err
		case "mark-paid":
			if status != "SENT" && status != "OVERDUE" && status != "PARTIAL" {
				problem = "Only sent, overdue, or partial invoices can be marked as paid"
				return nil
			}
			message = "Invoice ditandai sudah dibayar"
			_, err := tx.Exec(ctx, "UPDATE invoices SET status='PAID',paid_at=now() WHERE id=$1", id)
			return err
		}
		return invalid
	})
	if errors.Is(err, pgx.ErrNoRows) {
		s.fail(w, 404)
		return
	}
	if err != nil {
		s.fail(w, 409)
		return
	}
	if action == "delete" && problem == "" {
		s.invoiceRedirect(w, r, "", "", "Invoice berhasil dihapus")
		return
	}
	s.invoiceRedirect(w, r, num, problem, message)
}
