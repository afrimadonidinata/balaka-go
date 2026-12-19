package web

import (
	"context"
	"github.com/jackc/pgx/v5"
)

func init() {
	const scope = "assets:write"
	registerEndpoint("POST /api/fixed-assets", scope, "ASSET_CREATE", insertRow(`INSERT INTO fixed_assets(asset_code,name,id_category,purchase_date,purchase_cost,depreciation_start_date,residual_value,useful_life_months,book_value,id_asset_account,id_accumulated_depreciation_account,id_depreciation_expense_account)
 SELECT @assetCode,@name,id,@purchaseDate::date,@purchaseCost::numeric,coalesce(@depreciationStartDate::date,@purchaseDate::date),coalesce(@residualValue::numeric,0),useful_life_months,@purchaseCost::numeric,id_asset_account,id_accumulated_depreciation_account,id_depreciation_expense_account FROM asset_categories
 WHERE id=@categoryId::uuid AND active AND depreciation_method='STRAIGHT_LINE' AND useful_life_months>0 AND coalesce(@residualValue::numeric,0) BETWEEN 0 AND @purchaseCost::numeric AND @purchaseCost::numeric>0`))
	registerEndpoint("PUT /api/fixed-assets/{id}", scope, "ASSET_EDIT", mutate(`UPDATE fixed_assets SET asset_code=@assetCode,name=@name,location=coalesce(@location,location),updated_at=now() WHERE id=@id::uuid AND status<>'DISPOSED' AND purchase_date=@purchaseDate::date AND purchase_cost=@purchaseCost::numeric`))
	registerEndpoint("DELETE /api/fixed-assets/{id}", scope, "ASSET_DELETE", mutate(`DELETE FROM fixed_assets WHERE id=@id::uuid AND status='ACTIVE' AND id_purchase_transaction IS NULL AND NOT EXISTS(SELECT FROM depreciation_entries WHERE id_fixed_asset=@id::uuid)`))
	registerEndpoint("POST /api/fixed-assets/{id}/verification", scope, "ASSET_EDIT", insertRow(`INSERT INTO asset_verifications(id_fixed_asset,verification_year,verified_date,result,asset_condition,location,custodian,verified_by)
 SELECT id,@year::int,@date::date,@result::text,@condition,@location,@custodian,@actor FROM fixed_assets WHERE id=@id::uuid AND status<>'DISPOSED' AND purchase_date<=@date::date AND extract(year FROM @date::date)=@year::int AND @result::text IN ('FOUND','NOT_FOUND')`))
	registerEndpoint("POST /api/fixed-assets/{id}/disposal", scope, "ASSET_DISPOSE", insertRow(`INSERT INTO asset_disposals(record_number,id_fixed_asset,disposal_type,disposal_date,reason,proceeds,purchase_cost,accumulated_depreciation,book_value,gain_loss,id_proceeds_account,status,created_by)
 SELECT 'AD-'||left(gen_random_uuid()::text,24),id,@type,@date::date,@reason,coalesce(@proceeds::numeric,0),purchase_cost,accumulated_depreciation,book_value,coalesce(@proceeds::numeric,0)-book_value,@proceedsAccountId::uuid,'DRAFT',@actor
 FROM fixed_assets WHERE id=@id::uuid AND status<>'DISPOSED' AND coalesce(last_depreciation_date,purchase_date)<=@date::date AND NOT EXISTS(SELECT FROM asset_disposals WHERE id_fixed_asset=@id::uuid AND status='DRAFT') AND NOT EXISTS(SELECT FROM depreciation_entries WHERE id_fixed_asset=@id::uuid AND status='PENDING') FOR UPDATE`))
	registerEndpoint("POST /api/fixed-assets/disposals/{id}/cancel", scope, "ASSET_DISPOSE", mutate("UPDATE asset_disposals SET status='CANCELLED' WHERE id=@id::uuid AND status='DRAFT'"))
	const dep = "POST /api/fixed-assets/depreciation/"
	const permission = "ASSET_DEPRECIATE"
	registerEndpoint(dep+"generate", scope, permission, mutate(`WITH due AS (SELECT *,date_trunc('month',depreciation_start_date)+make_interval(months=>depreciation_periods_completed) start_month,
 CASE WHEN depreciation_periods_completed+1=useful_life_months THEN book_value-residual_value ELSE least(book_value-residual_value,round((purchase_cost-residual_value)/useful_life_months,2)) END amount FROM fixed_assets WHERE status='ACTIVE' AND depreciation_method='STRAIGHT_LINE' AND useful_life_months>0 FOR UPDATE)
 INSERT INTO depreciation_entries(id_fixed_asset,period_number,period_start,period_end,depreciation_amount,accumulated_depreciation,book_value,generated_at)
 SELECT id,depreciation_periods_completed+1,greatest(start_month,depreciation_start_date),start_month+interval '1 month - 1 day',amount,accumulated_depreciation+amount,book_value-amount,now() FROM due WHERE to_char(start_month,'YYYY-MM')=@period AND amount>0 ON CONFLICT DO NOTHING`))
	registerEndpoint(dep+"{id}/skip", scope, permission, mutate(`WITH skipped AS (UPDATE depreciation_entries SET status='SKIPPED' WHERE id=@id::uuid AND status='PENDING' RETURNING *)
 UPDATE fixed_assets f SET depreciation_periods_completed=s.period_number FROM skipped s WHERE f.id=s.id_fixed_asset AND f.status='ACTIVE' AND f.depreciation_periods_completed+1=s.period_number`))
	for path, filter := range map[string]string{"{id}/post": "id=@id::uuid", "post-all": "to_char(period_end,'YYYY-MM')=@period"} {
		registerEndpoint(dep+path, scope, permission, perform(func(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
			rows, e := list(ctx, tx, "SELECT id,id_fixed_asset asset FROM depreciation_entries WHERE status='PENDING' AND "+filter+" ORDER BY id FOR UPDATE", pgx.QueryExecModeExec, a)
			if e != nil {
				return e
			}
			if len(rows) == 0 {
				return pgx.ErrNoRows
			}
			for _, row := range rows {
				if e = depreciate(ctx, tx, pgx.NamedArgs{"actor": a["actor"], "id": row["asset"], "pending": row["id"]}); e != nil {
					return e
				}
			}
			return nil
		}))
	}
}
