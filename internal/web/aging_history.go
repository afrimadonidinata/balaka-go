package web

import "strings"

// Like the other Go-only extensions, keep this outside the Java Flyway inventory.
// A cancelled document may subsequently be hard-deleted by the billing UI.
const agingSchema = `
CREATE TABLE IF NOT EXISTS balaka_aging_cancellations (
 kind text NOT NULL, document_id uuid NOT NULL, party_id uuid NOT NULL,
 number text NOT NULL, recognized date NOT NULL, due date NOT NULL,
 gross numeric(20,2) NOT NULL, cancelled date NOT NULL,
 PRIMARY KEY(kind,document_id));
CREATE TABLE IF NOT EXISTS balaka_aging_adjustments (
 kind text NOT NULL CHECK(kind IN ('invoice','bill')), document_id uuid NOT NULL,
 reference text NOT NULL, effective date NOT NULL,
 reason text NOT NULL CHECK(reason IN ('credit','write_off','reversal')),
 amount numeric(20,2) NOT NULL CHECK(amount>0),
 PRIMARY KEY(kind,document_id,reference))`

func agingNames(invoice bool) *strings.Replacer {
	if invoice {
		return strings.NewReplacer("DOC", "invoice", "PARTY", "client", "CONTROL", "receivable", "SIGN", "1")
	}
	return strings.NewReplacer("DOC", "bill", "PARTY", "vendor", "CONTROL", "payable", "SIGN", "-1")
}

// Capture the pre-update state under the same row lock and statement snapshot.
func cancelDocumentSQL(invoice bool) string {
	key := "bill_number"
	if invoice {
		key = "id"
	}
	return agingNames(invoice).Replace(`WITH original AS (
 SELECT * FROM DOCs WHERE ` + key + `=$1 AND status NOT IN ('PAID','CANCELLED') FOR UPDATE
), history AS (
 INSERT INTO balaka_aging_cancellations(kind,document_id,party_id,number,recognized,due,gross,cancelled)
 SELECT 'DOC',id,id_PARTY,DOC_number,DOC_date,due_date,amount+tax_amount,current_date
 FROM original WHERE status<>'DRAFT'
)
UPDATE DOCs SET status='CANCELLED' FROM original o WHERE DOCs.id=o.id`)
}

// Use the billing journal's effective document date. Payment entry time is
// unrelated to payment_date. paid_at only settles the manually marked remainder.
const agingSQL = `
WITH documents AS (
 SELECT id,id_PARTY AS party,DOC_number AS num,DOC_date AS recognized,due_date AS due,
 amount+tax_amount AS gross,paid_at
 FROM DOCs WHERE DOC_date<=$1 AND status NOT IN ('DRAFT','CANCELLED')
 UNION ALL
 SELECT document_id,party_id,number,recognized,due,gross,NULL
 FROM balaka_aging_cancellations WHERE kind='DOC' AND recognized<=$1 AND cancelled>$1
), payments AS (
 SELECT id_DOC AS id, sum(amount) AS recorded,
 coalesce(sum(amount) FILTER (WHERE payment_date<=$1),0) AS paid
 FROM DOC_payments GROUP BY id_DOC
), adjustments AS (
 SELECT document_id,sum(CASE WHEN reason='reversal' THEN -amount ELSE amount END) AS reduction
 FROM balaka_aging_adjustments WHERE kind='DOC' AND effective<=$1 GROUP BY document_id
), items AS (
 SELECT p.code,p.name,d.num,d.recognized,d.due,d.gross,
 d.gross-coalesce(x.paid,0)-coalesce(a.reduction,0)-
 CASE WHEN d.paid_at::date<=$1 THEN greatest(d.gross-coalesce(x.recorded,0),0) ELSE 0 END AS balance
 FROM documents d JOIN PARTYs p ON p.id=d.party
 LEFT JOIN payments x ON x.id=d.id LEFT JOIN adjustments a ON a.document_id=d.id
), ledger AS (
 SELECT (SELECT id_CONTROL_account FROM company_config LIMIT 1) AS account
), comparison AS (
 SELECT account IS NOT NULL AS configured,
 (SELECT coalesce(sum(j.debit_amount-j.credit_amount),0)*SIGN ` + postedSQL + `
 AND j.id_account=ledger.account AND t.transaction_date<=$1) AS gl,
 EXISTS(SELECT FROM DOCs d WHERE d.DOC_date<=$1 AND
 ((d.status='CANCELLED' AND NOT EXISTS(SELECT FROM balaka_aging_cancellations c WHERE c.kind='DOC' AND c.document_id=d.id))
 OR (d.status='PAID' AND d.paid_at IS NULL AND d.amount+d.tax_amount>coalesce((SELECT recorded FROM payments WHERE id=d.id),0)))) AS incomplete
 FROM ledger
)
SELECT configured,gl,incomplete,coalesce(code,''),coalesce(name,''),coalesce(num,''),
 coalesce(recognized::text,''),coalesce(due::text,''),coalesce(gross,0),coalesce(balance,0),coalesce($1::date-due,0)
FROM comparison LEFT JOIN items ON balance>0 ORDER BY name,code,due,num`
