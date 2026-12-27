package web

import (
	"context"
	"encoding/json"
	"github.com/afrimadonidinata/balaka-go/internal/asset"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
	"time"
)

func init() {
	choices["category"] = "SELECT id,code label FROM asset_categories WHERE active AND depreciation_method='STRAIGHT_LINE'"
	choices["asset"] = "SELECT id,asset_code label FROM fixed_assets WHERE status<>'DISPOSED'"
	choices["schedule"] = "SELECT id,code label FROM amortization_schedules WHERE status='ACTIVE'"
	operations = append(operations, operation{"fixed-assets", "Aset tetap", "ASSET_VIEW", `SELECT purchase_date, purchase_cost::text cost,
 count(*) FILTER (WHERE status<>'DISPOSED') OVER () owned,
 coalesce(sum(book_value) FILTER (WHERE status<>'DISPOSED') OVER (),0)::text total_book,
 asset_code||' · '||name title,'Buku '||book_value||' · Akumulasi '||accumulated_depreciation||coalesce(' · Laba/rugi '||gain_loss_on_disposal,'')||coalesce(' · '||(SELECT result FROM asset_verifications WHERE id_fixed_asset=f.id ORDER BY verification_year DESC LIMIT 1),'') detail,status state FROM fixed_assets f ORDER BY asset_code`, []action{
		{"new", "Beli aset", "ASSET_CREATE", "code:Kode name:Nama category:Kategori:category date:Tanggal:date amount:Harga:positive residual:Residu:money bank:Bank:bank", buyAsset},
		{"depreciate", "Susutkan satu bulan", "ASSET_DEPRECIATE", "id:Aset:asset", depreciate},
		{"verify", "Verifikasi fisik", "ASSET_EDIT", "id:Aset:asset date:Tanggal:date result:Hasil:FOUND,NOT_FOUND condition:Kondisi:GOOD,MINOR_DAMAGE,MAJOR_DAMAGE location:Lokasi custodian:Penanggung_jawab", execute(`INSERT INTO asset_verifications(id_fixed_asset,verification_year,verified_date,result,asset_condition,location,custodian,verified_by) SELECT id,extract(year FROM @date::date),@date::date,@result,CASE WHEN @result::varchar='FOUND' THEN @condition END,CASE WHEN @result::varchar='FOUND' THEN @location END,CASE WHEN @result::varchar='FOUND' THEN @custodian END,@actor FROM fixed_assets WHERE id=@id::uuid AND status<>'DISPOSED' AND purchase_date<=@date::date`)},
		{"dispose", "Lepas aset", "ASSET_DISPOSE", "id:Aset:asset ref:Nomor date:Tanggal:date type:Jenis:SOLD,WRITTEN_OFF,GIFTED,TRANSFERRED amount:Hasil:money bank:Bank:bank pnl:Akun_laba_atau_rugi:account reason:Alasan", dispose},
	}}, operation{"amortization", "Amortisasi", "AMORTIZATION_VIEW", `SELECT id,code title,name,start_date,end_date,total_periods,completed_periods,total_amount::text amount,completed_periods||' periode · Sisa '||remaining_amount detail,status state FROM amortization_schedules WHERE deleted_at IS NULL ORDER BY start_date DESC,code`, []action{
		{"new", "Jadwal biaya dibayar di muka", "AMORTIZATION_CREATE", "code:Kode date:Mulai:date amount:Jumlah:positive periods:Bulan:positive source:Akun_asal:account target:Beban:account", execute(`INSERT INTO amortization_schedules(id,code,name,schedule_type,id_source_account,id_target_account,total_amount,period_amount,start_date,end_date,total_periods,remaining_amount) SELECT gen_random_uuid(),@code,@code,'PREPAID_EXPENSE',@source::uuid,@target::uuid,@amount::numeric,round(@amount::numeric/@periods::int,2),@date::date,@date::date+make_interval(months=>@periods::int)-interval '1 day',@periods::int,@amount::numeric WHERE @periods::int BETWEEN 1 AND 600 AND @source<>@target`)},
		{"post", "Posting satu bulan", "AMORTIZATION_POST", "id:Jadwal:schedule", amortize},
	}})
}
func entry(id string, amount decimal.Decimal) line {
	l := line{AccountID: id}
	if amount.IsPositive() {
		l.Debit = json.Number(amount.String())
	} else {
		l.Credit = json.Number(amount.Abs().String())
	}
	return l
}
func book(ctx context.Context, tx pgx.Tx, user, date, desc string, lines ...line) (string, error) {
	in := posting{TransactionDate: date, Description: desc}
	for _, l := range lines {
		if l.Credit != "0" {
			in.Lines = append(in.Lines, l)
		}
	}
	id, e := createJournal(ctx, tx, in, user, "", true)
	if e != nil {
		return "", e
	}
	return id, postJournal(ctx, tx, id, user)
}
func buyAsset(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
	var account, id string
	err := tx.QueryRow(ctx, `INSERT INTO fixed_assets(asset_code,name,id_category,purchase_date,purchase_cost,depreciation_start_date,residual_value,useful_life_months,book_value,id_asset_account,id_accumulated_depreciation_account,id_depreciation_expense_account,id_funding_account)
 SELECT @code,@name,id,@date::date,@amount::numeric,@date::date,@residual::numeric,useful_life_months,@amount::numeric,id_asset_account,id_accumulated_depreciation_account,id_depreciation_expense_account,@bank::uuid FROM asset_categories WHERE id=@category::uuid AND active AND depreciation_method='STRAIGHT_LINE' AND @amount::numeric>@residual::numeric AND useful_life_months>0 RETURNING id::text,id_asset_account::text`, pgx.QueryExecModeExec, a).Scan(&id, &account)
	if err != nil {
		return err
	}
	amount := dec(value(a, "amount"))
	trx, e := book(ctx, tx, value(a, "actor"), value(a, "date"), "Beli "+value(a, "code"), entry(account, amount), entry(value(a, "bank"), amount.Neg()))
	if e != nil {
		return e
	}
	_, e = tx.Exec(ctx, "UPDATE fixed_assets SET id_purchase_transaction=$1 WHERE id=$2", trx, id)
	return e
}
func depreciate(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
	var expense, acc, amount, date string
	e := tx.QueryRow(ctx, `SELECT id_depreciation_expense_account::text,id_accumulated_depreciation_account::text,
 (CASE WHEN depreciation_periods_completed+1=useful_life_months THEN book_value-residual_value ELSE least(book_value-residual_value,round((purchase_cost-residual_value)/useful_life_months,2)) END)::text,
 (date_trunc('month',depreciation_start_date)+make_interval(months=>depreciation_periods_completed+1)-interval '1 day')::date::text FROM fixed_assets WHERE id=$1 AND status='ACTIVE' AND depreciation_method='STRAIGHT_LINE' AND useful_life_months>0 FOR UPDATE`, a["id"]).Scan(&expense, &acc, &amount, &date)
	if e != nil {
		return e
	}
	trx, e := book(ctx, tx, value(a, "actor"), date, "Penyusutan aset", entry(expense, dec(amount)), entry(acc, dec(amount).Neg()))
	if e != nil {
		return e
	}
	a["trx"] = trx
	a["date"] = date
	a["amount"] = amount
	if a["pending"] != nil {
		return execute(`WITH posted AS (UPDATE depreciation_entries SET status='POSTED',id_transaction=@trx::uuid,posted_at=now() WHERE id=@pending::uuid AND id_fixed_asset=@id::uuid AND status='PENDING' AND depreciation_amount=@amount::numeric AND period_end=@date::date RETURNING *) UPDATE fixed_assets f SET accumulated_depreciation=p.accumulated_depreciation,book_value=p.book_value,last_depreciation_date=p.period_end,depreciation_periods_completed=p.period_number,status=CASE WHEN p.book_value=f.residual_value THEN 'FULLY_DEPRECIATED' ELSE f.status END FROM posted p WHERE f.id=p.id_fixed_asset AND p.period_number=f.depreciation_periods_completed+1`)(ctx, tx, a)
	}
	return execute(`WITH changed AS (UPDATE fixed_assets SET accumulated_depreciation=accumulated_depreciation+@amount::numeric,book_value=book_value-@amount::numeric,last_depreciation_date=@date::date,depreciation_periods_completed=depreciation_periods_completed+1,status=CASE WHEN book_value-@amount::numeric=residual_value THEN 'FULLY_DEPRECIATED' ELSE status END WHERE id=@id::uuid RETURNING *)
 INSERT INTO depreciation_entries(id_fixed_asset,period_number,period_start,period_end,depreciation_amount,accumulated_depreciation,book_value,status,id_transaction,generated_at,posted_at) SELECT id,depreciation_periods_completed,greatest(depreciation_start_date,date_trunc('month',@date::date)::date),@date::date,@amount::numeric,accumulated_depreciation,book_value,'POSTED',@trx::uuid,now(),now() FROM changed`)(ctx, tx, a)
}
func dispose(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
	var account, acc, cost, dep, remaining string
	e := tx.QueryRow(ctx, `SELECT id_asset_account::text,id_accumulated_depreciation_account::text,purchase_cost::text,accumulated_depreciation::text,book_value::text FROM fixed_assets WHERE id=$1 AND status<>'DISPOSED' AND coalesce(last_depreciation_date,purchase_date)<=$2::text::date FOR UPDATE`, a["id"], a["date"]).Scan(&account, &acc, &cost, &dep, &remaining)
	if e != nil {
		return e
	}
	price, bv := dec(value(a, "amount")), dec(remaining)
	effect, e := asset.Calculate(asset.DisposalType(value(a, "type")), &price, &bv, decimal.Zero)
	if e != nil {
		return e
	}
	trx, e := book(ctx, tx, value(a, "actor"), value(a, "date"), "Pelepasan "+value(a, "ref"), entry(acc, dec(dep)), entry(value(a, "bank"), price), entry(account, dec(cost).Neg()), entry(value(a, "pnl"), effect.GainLoss.Neg()))
	if e != nil {
		return e
	}
	a["trx"] = trx
	a["gain"] = effect.GainLoss.String()
	return execute(`WITH changed AS (UPDATE fixed_assets SET status='DISPOSED',disposal_date=@date::date,disposal_type=@type,disposal_proceeds=@amount::numeric,gain_loss_on_disposal=@gain::numeric,id_disposal_transaction=@trx::uuid WHERE id=@id::uuid RETURNING *)
 INSERT INTO asset_disposals(record_number,id_fixed_asset,disposal_type,disposal_date,reason,proceeds,purchase_cost,accumulated_depreciation,book_value,gain_loss,id_proceeds_account,id_transaction,status,created_by) SELECT @ref,id,disposal_type,disposal_date,@reason,disposal_proceeds,purchase_cost,accumulated_depreciation,book_value,gain_loss_on_disposal,@bank::uuid,id_disposal_transaction,'POSTED',@actor FROM changed`)(ctx, tx, a)
}
func amortize(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
	var source, target, amount string
	var start, end time.Time
	e := tx.QueryRow(ctx, `SELECT id_source_account::text,id_target_account::text,(CASE WHEN completed_periods+1=total_periods THEN remaining_amount ELSE period_amount END)::text,start_date+make_interval(months=>completed_periods),start_date+make_interval(months=>completed_periods+1)-interval '1 day' FROM amortization_schedules WHERE id=$1 AND status='ACTIVE' AND schedule_type='PREPAID_EXPENSE' AND frequency='MONTHLY' AND deleted_at IS NULL FOR UPDATE`, a["id"]).Scan(&source, &target, &amount, &start, &end)
	if e != nil {
		return e
	}
	trx, e := book(ctx, tx, value(a, "actor"), end.Format(time.DateOnly), "Amortisasi", entry(target, dec(amount)), entry(source, dec(amount).Neg()))
	if e != nil {
		return e
	}
	a["trx"] = trx
	a["start"] = start.Format(time.DateOnly)
	a["end"] = end.Format(time.DateOnly)
	a["amount"] = amount
	return execute(`WITH changed AS (UPDATE amortization_schedules SET remaining_amount=remaining_amount-@amount::numeric,amortized_amount=amortized_amount+@amount::numeric,completed_periods=completed_periods+1,status=CASE WHEN completed_periods+1=total_periods THEN 'COMPLETED' ELSE status END WHERE id=@id::uuid AND remaining_amount>=@amount::numeric RETURNING *)
 INSERT INTO amortization_entries(id,id_schedule,period_number,period_start,period_end,amount,id_journal_entry,journal_number,status,generated_at,posted_at) SELECT gen_random_uuid(),c.id,c.completed_periods,@start::date,@end::date,@amount::numeric,j.id,j.journal_number,'POSTED',now(),now() FROM changed c JOIN journal_entries j ON j.id_transaction=@trx::uuid AND j.debit_amount>0`)(ctx, tx, a)
}
