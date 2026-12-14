package security

import "testing"

func TestPermissions(t *testing.T) {
	for _, c := range []struct {
		role        string
		allow, deny []string
	}{
		{"STAFF", []string{"DASHBOARD_VIEW", "TRANSACTION_VIEW", "TRANSACTION_CREATE"}, []string{"USER_VIEW", "USER_CREATE", "PAYROLL_VIEW", "TRANSACTION_EDIT", "TRANSACTION_POST"}},
		{"EMPLOYEE", []string{"OWN_PAYSLIP_VIEW", "OWN_PROFILE_VIEW", "OWN_PROFILE_EDIT"}, []string{"DASHBOARD_VIEW", "TRANSACTION_VIEW", "PAYROLL_VIEW", "USER_VIEW", "EMPLOYEE_VIEW"}},
		{"AUDITOR", []string{"DASHBOARD_VIEW", "TRANSACTION_VIEW", "REPORT_VIEW", "PAYROLL_VIEW", "AUDIT_LOG_VIEW"}, []string{"TRANSACTION_CREATE", "TRANSACTION_EDIT", "TRANSACTION_POST", "USER_VIEW"}},
		{"ADMIN", []string{"USER_VIEW", "USER_CREATE", "USER_ASSIGN_ROLES", "TRANSACTION_POST"}, nil},
	} {
		for _, p := range c.allow {
			if !Can([]string{c.role}, p) {
				t.Errorf("%s missing %s", c.role, p)
			}
		}
		for _, p := range c.deny {
			if Can([]string{c.role}, p) {
				t.Errorf("%s granted %s", c.role, p)
			}
		}
	}
	if !Can([]string{"EMPLOYEE", "ADMIN"}, "USER_VIEW") || Can([]string{"UNKNOWN"}, "USER_VIEW") {
		t.Fatal("role union")
	}
}
