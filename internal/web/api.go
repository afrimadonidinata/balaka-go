package web

import (
	"crypto/rand"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

type obj = map[string]any

func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func problem(w http.ResponseWriter, status int, code string) { respond(w, status, obj{"error": code}) }

var routes = map[string]string{
	"/api/self-test": "self-test:read", "/api/self-test/trace": "self-test:read",
	"/api/drafts/accounts":     "accounts:read",
	"/api/drafts/templates":    "templates:read",
	"/api/drafts/from-text":    "drafts:create",
	"/api/drafts/from-receipt": "drafts:create",
	"/api/drafts/{id}":         "drafts:read",
	"/api/device/code":         "",
	"/api/device/token":        "",
	"/api/oauth/token":         "",
}
var uuidPath = regexp.MustCompile("^/api/drafts/[0-9a-fA-F-]{36}$")

func method(path string) string {
	switch path {
	case "/api/device/code", "/api/device/token", "/api/oauth/token", "/api/drafts/from-text", "/api/drafts/from-receipt":
		return "POST"
	}
	return "GET"
}
func docs(w http.ResponseWriter) {
	paths := obj{}
	for path, scope := range routes {
		responses := obj{"400": obj{"description": "Invalid request"}, "401": obj{"description": "Invalid credentials"}, "429": obj{"description": "Rate limited"}}
		code := "200"
		if path == "/api/drafts/from-text" || path == "/api/drafts/from-receipt" {
			code = "201"
		}
		responses[code] = obj{"description": "Success"}
		op := obj{"responses": responses}
		if scope != "" {
			op["security"] = []obj{{"bearerAuth": []string{}}}
			op["x-scope"] = scope
			responses["403"] = obj{"description": "Insufficient scope or permission"}
		}
		if strings.Contains(path, "{id}") {
			op["parameters"] = []obj{{"name": "id", "in": "path", "required": true, "schema": obj{"type": "string", "format": "uuid"}}}
			responses["400"] = obj{"description": "Invalid request or unknown draft"}
		}
		paths[path] = obj{strings.ToLower(method(path)): op}
	}
	documented := append([]billRoute(nil), billRoutes...)
	for key, rule := range resourceRules {
		verb, path, _ := strings.Cut(key, " ")
		documented = append(documented, billRoute{path, verb, rule.scope, rule.permission})
	}
	for _, route := range documented {
		path, _ := paths[route.path].(obj)
		if path == nil {
			path = obj{}
			paths[route.path] = path
		}
		responses := obj{"400": obj{"description": "Invalid request"}, "401": obj{"description": "Invalid credentials"}, "403": obj{"description": "Insufficient scope or permission"}, "404": obj{"description": "Resource not found"}, "409": obj{"description": "Invalid resource state"}}
		code := "200"
		if route.method == "DELETE" && route.path == "/api/payroll/{id}" {
			code = "204"
		}
		if route.method == "POST" && route.path != "/api/templates" && !strings.Contains(route.path, "{id}") {
			code = "201"
		}
		if _, ok := endpoints[route.method+" "+route.path]; ok {
			code = "200"
			if route.method == "DELETE" && route.path != "/api/transactions/purge-voided" {
				code = "204"
			}
			if route.method == "POST" {
				switch route.path {
				case "/api/drafts", "/api/transactions/{id}/documents", "/api/transactions/{id}/tax-details", "/api/employees/{id}/salary-components", "/api/payroll/{id}/additions", "/api/benefits-in-kind", "/api/bank-reconciliation/statements/import", "/api/bank-reconciliation/reconciliations", "/api/fixed-assets", "/api/fixed-assets/{id}/disposal", "/api/fixed-assets/{id}/verification", "/api/tax-filings", "/api/tax-filings/{id}/documents", "/api/withholding/payees", "/api/withholding/payments", "/api/withholding/deposits", "/api/sales-tax-chain/invoices/{id}/faktur", "/api/sales-tax-chain/invoices/{id}/bupot", "/api/analysis/reports":
					code = "201"
				}
			}
		}
		responses[code] = obj{"description": "Success"}
		op := obj{"responses": responses, "x-scope": route.scope, "security": []obj{{"bearerAuth": []string{}}}}
		var parameters []obj
		for _, name := range []string{"id", "child", "period"} {
			if strings.Contains(route.path, "{"+name+"}") {
				schema := obj{"type": "string"}
				if name != "period" {
					schema["format"] = "uuid"
				}
				parameters = append(parameters, obj{"name": name, "in": "path", "required": true, "schema": schema})
			}
		}
		if len(parameters) > 0 {
			op["parameters"] = parameters
		}
		path[strings.ToLower(route.method)] = op
	}
	respond(w, 200, obj{"openapi": "3.0.3", "info": obj{"title": "Balaka API", "version": "1.0"}, "paths": paths, "components": obj{"securitySchemes": obj{"bearerAuth": obj{"type": "http", "scheme": "bearer"}}}})
}
func decode(r *http.Request, v any) bool {
	d := json.NewDecoder(r.Body)
	return d.Decode(v) == nil && d.Decode(new(any)) == io.EOF
}
func (s *Server) api(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !s.limits.Allow("api:"+clientIP(r), 100, time.Minute, time.Now()) {
		problem(w, 429, "rate_limit")
		return
	}
	limit := int64(16384)
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		limit = security.MaxLogo + 16384
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	path := r.URL.Path
	if analysisID.MatchString(path) {
		path = "/api/analysis/transactions/{id}"
	} else if ledgerID.MatchString(path) {
		path = "/api/analysis/accounts/{id}/ledger"
	}
	changing := draftChange(path, r.Method)
	if uuidPath.MatchString(path) {
		path = "/api/drafts/{id}"
	}
	scope, ok := routes[path]
	resource, resourceID, _ := endpointKey(r)
	rule, extra := resourceRules[resource]
	if extra {
		scope, ok = rule.scope, true
	}
	bill, billKey := matchBillRoute(path, r.Method)
	if bill != nil {
		if bill.method != r.Method {
			problem(w, 405, "method_not_allowed")
			return
		}
		scope, ok = bill.scope, true
	}
	if changing {
		scope = "drafts:create"
		ok = true
		if r.Method == "POST" {
			scope = "drafts:approve"
		}
	}
	if !extra && isJournalAPI(path) {
		ok = true
		scope = "transactions:post"
	}
	if isAccountAPI(path) {
		ok = true
		scope = "accounts:read"
		if r.Method != "GET" {
			scope = "accounts:write"
		}
	}
	if !ok {
		problem(w, 404, "not_found")
		return
	}
	if !extra && bill == nil && !changing && !isJournalAPI(path) && !isAccountAPI(path) && r.Method != method(path) {
		problem(w, 405, "method_not_allowed")
		return
	}
	if scope == "" {
		s.exchange(w, r)
		return
	}
	if r.Header.Get("Authorization") == "" && cookie(r, "sid") != "" {
		s.mu.Lock()
		session, exists := s.sessions[cookie(r, "sid")]
		s.mu.Unlock()
		if exists && time.Now().Before(session.until) {
			// Only a complete web login is a session-only authorization failure.
			_, roles, forced, enabled, err := s.sessionIdentity(r, session)
			if err == nil && !forced && (!enabled || session.verified) && (enabled || !s.required(roles)) {
				problem(w, 403, "bearer_required")
				return
			}
		}
	}
	// The UUID prefix indexes the bcrypt verifier without scanning every active token.
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	id, _, _ := strings.Cut(token, ".")
	var hash, scopes, name string
	var roles []string
	var enabled bool
	if !ok || len(id) != 36 || len(token) != 63 || s.db.QueryRow(ctx, "SELECT token_hash FROM device_tokens WHERE id=$1 AND revoked_at IS NULL AND expires_at>now()", id).Scan(&hash) != nil || bcrypt.CompareHashAndPassword([]byte(hash), []byte(token)) != nil ||
		s.db.QueryRow(ctx, `UPDATE device_tokens t SET last_used_at=now(),last_used_ip=$2 FROM users u WHERE t.id=$1 AND t.id_user=u.id AND u.active AND u.deleted_at IS NULL AND NOT u.password_change_required AND t.revoked_at IS NULL AND t.expires_at>now() RETURNING t.scopes,u.username,u.mfa_enabled,ARRAY(SELECT role FROM user_roles WHERE id_user=u.id)`, id, clientIP(r)).Scan(&scopes, &name, &enabled, &roles) != nil || s.required(roles) && !enabled {
		w.Header().Set("WWW-Authenticate", "Bearer")
		problem(w, 401, "invalid_token")
		return
	}
	if strings.Contains(","+scopes+",", ","+scope+",") {
		if extra {
			if endpoints[resource].permission != "" {
				s.serveEndpoint(w, r, name, roles, resource)
				return
			}
			if !security.Can(roles, rule.permission) {
				problem(w, 403, "forbidden")
				return
			}
			s.resourceAPI(w, r, name, roles, resource, resourceID)
			return
		}
		if bill != nil && security.Can(roles, bill.permission) {
			s.billAPI(w, r, bill, billKey, name)
			return
		}
		if bill != nil {
			problem(w, 403, "insufficient_scope")
			return
		}
		for _, p := range security.ScopePermissions[scope] {
			if security.Can(roles, p) {
				if scope == "analysis:read" {
					s.analysis(w, r, name)
					return
				}
				if scope == "self-test:read" {
					s.selfTest(w, r, name, roles)
					return
				}
				if changing {
					s.convert(w, r, name, roles)
					return
				}
				if !extra && isJournalAPI(path) {
					s.journalAPI(w, r, name, roles)
					return
				}
				if isAccountAPI(path) {
					s.chart(w, r, name, roles, true)
					return
				}
				s.draftAPI(w, r, path, name)
				return
			}
		}
	}
	problem(w, 403, "insufficient_scope")
}

func (s *Server) exchange(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	invalid := func() { problem(w, 400, "invalid_request") }
	failure := func() { problem(w, 500, "server_error") }
	var input struct{ ClientID, DeviceCode string }
	oauth := r.URL.Path == "/api/oauth/token"
	if !oauth && !decode(r, &input) {
		invalid()
		return
	}
	if r.URL.Path == "/api/device/code" {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil || !net.ParseIP(host).IsLoopback() && host != "localhost" || strings.TrimSpace(input.ClientID) == "" || len(input.ClientID) > 50 {
			invalid()
			return
		}
		uri := "http://" + r.Host + "/device"
		const chars = "BCDFGHJKLMNPQRSTVWXYZ"
		code := ""
		for i := range 8 {
			if i == 4 {
				code += "-"
			}
			n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(chars))))
			code += string(chars[n.Int64()])
		}
		device := rand.Text() + rand.Text()
		_, err = s.db.Exec(ctx, `INSERT INTO device_codes(device_code,user_code,verification_uri,client_id,expires_at) VALUES($1,$2,$3,$4,now()+interval '15 minutes')`, device, code, uri, input.ClientID)
		if err != nil {
			failure()
			return
		}
		respond(w, 200, obj{"deviceCode": device, "userCode": code, "verificationUri": uri, "expiresIn": 900, "interval": 5})
		return
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		failure()
		return
	}
	defer tx.Rollback(ctx)
	var uid, client, name, id string
	scopes, seconds := security.AllScopes, 2592000
	if oauth {
		if r.ParseForm() != nil {
			invalid()
			return
		}
		if r.PostForm.Get("grant_type") != "client_credentials" {
			problem(w, 400, "unsupported_grant_type")
			return
		}
		c, secret, ok := r.BasicAuth()
		if !ok {
			c = r.PostForm.Get("client_id")
			secret = r.PostForm.Get("client_secret")
		}
		client = c
		var hash string
		if len(secret) > 72 || tx.QueryRow(ctx, `SELECT id_user::text,client_secret_hash,scopes,left('service:'||name,100) FROM api_clients WHERE client_id=$1 AND active FOR UPDATE`, client).Scan(&uid, &hash, &scopes, &name) != nil || bcrypt.CompareHashAndPassword([]byte(hash), []byte(secret)) != nil {
			problem(w, 401, "invalid_client")
			return
		}
		seconds = 3600
		if _, err = tx.Exec(ctx, "UPDATE api_clients SET last_used_at=now() WHERE client_id=$1", client); err != nil {
			failure()
			return
		}
	} else {
		var status string
		if tx.QueryRow(ctx, `DELETE FROM device_codes WHERE device_code=$1 RETURNING CASE WHEN expires_at<=now() THEN 'EXPIRED' ELSE status END,coalesce(id_user::text,''),client_id`, input.DeviceCode).Scan(&status, &uid, &client) != nil {
			invalid()
			return
		}
		switch status {
		case "AUTHORIZED":
		case "PENDING":
			problem(w, 400, "authorization_pending")
			return
		case "DENIED":
			problem(w, 400, "access_denied")
			return
		default:
			problem(w, 400, "expired_token")
			return
		}
		name = client
	}
	if tx.QueryRow(ctx, "SELECT gen_random_uuid()::text FROM users WHERE id=$1 AND active AND deleted_at IS NULL AND NOT password_change_required FOR SHARE", uid).Scan(&id) != nil {
		problem(w, 401, "invalid_client")
		return
	}
	token := id + "." + rand.Text()
	hashed, err := bcrypt.GenerateFromPassword([]byte(token), bcrypt.DefaultCost)
	if err != nil {
		failure()
		return
	}
	_, err = tx.Exec(ctx, `INSERT INTO device_tokens(id,id_user,token_hash,device_name,client_id,scopes,expires_at) VALUES($1,$2,$3,$4,$5,$6,now()+make_interval(secs=>$7))`, id, uid, string(hashed), name, client, scopes, seconds)
	if err != nil || tx.Commit(ctx) != nil {
		failure()
		return
	}
	if oauth {
		respond(w, 200, obj{"access_token": token, "token_type": "Bearer", "expires_in": seconds, "scope": strings.ReplaceAll(scopes, ",", " ")})
		return
	}
	respond(w, 200, obj{"accessToken": token, "tokenType": "Bearer", "expiresIn": seconds, "scope": scopes})
}

var money = regexp.MustCompile("^[0-9]{1,17}([.][0-9]{1,2})?$")

func (s *Server) draftAPI(w http.ResponseWriter, r *http.Request, path, name string) {
	ctx := r.Context()
	var data json.RawMessage
	var err error
	status := 200
	const fields = `json_build_object('draftId',id,'status',status,'merchant',merchant_name,'amount',amount,'transactionDate',transaction_date,'currency',currency,'source',api_source,
 'confidence',overall_confidence,'needsClarification',coalesce(overall_confidence < 0.85,false),'transactionId',id_transaction)`
	switch path {
	case "/api/drafts/accounts":
		err = s.db.QueryRow(ctx, `SELECT coalesce(json_agg(json_build_object('id',id,'code',account_code,'name',account_name,'type',account_type) ORDER BY account_code),'[]') FROM chart_of_accounts WHERE active AND NOT is_header`).Scan(&data)
	case "/api/drafts/templates":
		err = s.db.QueryRow(ctx, `SELECT coalesce(json_agg(json_build_object('id',id,'name',template_name,'category',category,'description',description,'semanticDescription',semantic_description,'keywords',keywords,'exampleMerchants',example_merchants,'typicalAmountMin',typical_amount_min,'typicalAmountMax',typical_amount_max,'merchantPatterns',merchant_patterns) ORDER BY template_name),'[]') FROM journal_templates WHERE active AND is_current_version`).Scan(&data)
	case "/api/drafts/{id}":
		err = s.db.QueryRow(ctx, "SELECT "+fields+" FROM draft_transactions WHERE id::text=$1", strings.TrimPrefix(r.URL.Path, "/api/drafts/")).Scan(&data)
		if err == pgx.ErrNoRows {
			problem(w, 400, "not_found")
			return
		}
	case "/api/drafts/from-text", "/api/drafts/from-receipt":
		var in struct {
			Merchant, TransactionDate, Currency, Category, Description, Source string
			Amount                                                             json.Number
			Confidence                                                         *float64
			RawText                                                            string
			Items                                                              []string
		}
		if !decode(r, &in) || strings.TrimSpace(in.Merchant) == "" || len(in.Merchant) > 255 || !money.MatchString(in.Amount.String()) || strings.Trim(in.Amount.String(), "0.") == "" || len(in.Currency) > 10 || len(in.Category) > 100 || len(in.Description) > 1000 || len(in.Source) > 50 || in.Confidence != nil && (*in.Confidence < 0 || *in.Confidence > 1) {
			problem(w, 400, "invalid_request")
			return
		}
		date, e := time.Parse(time.DateOnly, in.TransactionDate)
		if e != nil {
			problem(w, 400, "invalid_request")
			return
		}
		if date.Format(time.DateOnly) > time.Now().Format(time.DateOnly) {
			respond(w, 400, obj{"error": "invalid_request", "message": "Transaction date cannot be in the future"})
			return
		}
		metadata := obj{"category": in.Category, "description": in.Description}
		if path == "/api/drafts/from-receipt" && len(in.Items) > 0 {
			metadata["items"] = in.Items
		}
		if path != "/api/drafts/from-receipt" {
			in.RawText = ""
		}
		if in.Currency == "" {
			in.Currency = "IDR"
		}
		status = 201
		err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
			mapping, e := suggestMerchant(ctx, tx, in.Merchant)
			if e != nil {
				return e
			}
			if mapping != "" {
				_, e = tx.Exec(ctx, "UPDATE merchant_mappings SET match_count=match_count+1,last_used_at=now() WHERE id=$1", mapping)
				if e != nil {
					return e
				}
			}
			return tx.QueryRow(ctx, `INSERT INTO draft_transactions(source,merchant_name,amount,transaction_date,currency,api_source,created_by,overall_confidence,metadata,raw_ocr_text,id_merchant_mapping,id_suggested_template) VALUES('API',$1,$2::text::numeric,$3,$4,$5,$6,$7,$8::jsonb,nullif($9::text,''),nullif($10,'')::uuid,(SELECT id_template FROM merchant_mappings WHERE id::text=$10)) RETURNING `+fields, in.Merchant, in.Amount.String(), date, in.Currency, in.Source, name, in.Confidence, metadata, in.RawText, mapping).Scan(&data)
		})
	}
	if err != nil {
		problem(w, 500, "server_error")
		return
	}
	respond(w, status, data)
}
