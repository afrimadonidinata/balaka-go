package web

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

func dec(s string) decimal.Decimal { v, _ := decimal.NewFromString(s); return v }
func init() {
	choices["product"] = "SELECT id,code||' · '||name label FROM products WHERE active AND track_inventory ORDER BY code"
	choices["serviceRevenue"] = "SELECT id,account_code||' · '||account_name label FROM chart_of_accounts WHERE active AND NOT is_header AND deleted_at IS NULL AND account_type='REVENUE' ORDER BY account_code"
	choices["bom"] = "SELECT id,code label FROM bill_of_materials WHERE active ORDER BY code"
	move := func(kind string) func(context.Context, pgx.Tx, pgx.NamedArgs) error {
		return func(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
			qty := dec(value(a, "qty"))
			_, e := stock(ctx, tx, value(a, "product"), kind, qty, qty.Mul(dec(value(a, "cost"))).Round(2), a)
			return e
		}
	}
	operations = append(operations, operation{"inventory", "Persediaan", "INVENTORY_VIEW", `SELECT code,name,unit,track_inventory AS tracked,costing_method AS method,
 coalesce(quantity,0)::text AS qty,coalesce(total_cost,0)::text AS cost,coalesce(average_cost,0)::text AS average,
 coalesce(quantity,0)<=minimum_stock AS low
 FROM products p LEFT JOIN inventory_balances b ON b.id_product=p.id WHERE p.active ORDER BY code`, []action{
		{"new", "Tambah produk", "PRODUCT_CREATE", "code:Kode name:Nama unit:Satuan method:Metode:WEIGHTED_AVERAGE,FIFO", execute("INSERT INTO products(code,name,unit,costing_method,track_inventory) VALUES(@code,@name,@unit,@method,true)")},
		{"service", "Tambah jasa", "PRODUCT_CREATE", "code:Kode name:Nama unit:Satuan revenue:Akun_pendapatan:serviceRevenue", execute("INSERT INTO products(code,name,unit,track_inventory,id_sales_account) VALUES(@code,@name,@unit,false,@revenue::uuid)")},
		{"buy", "Pembelian", "INVENTORY_PURCHASE", "product:Produk:product date:Tanggal:date qty:Jumlah:positive cost:Harga_satuan:positive ref:Referensi", move("PURCHASE")},
		{"adjust-in", "Penyesuaian stok masuk", "INVENTORY_ADJUST", "product:Produk:product date:Tanggal:date qty:Jumlah:positive cost:Harga_satuan:positive ref:Referensi", move("ADJUSTMENT_IN")},
		{"sell", "Penjualan", "INVENTORY_SALE", "product:Produk:product date:Tanggal:date qty:Jumlah:positive ref:Referensi", move("SALE")},
	}}, operation{"production-orders", "Produksi", "INVENTORY_VIEW", `SELECT o.order_number AS number,to_char(o.order_date,'DD-MM-YYYY') AS date,
 b.code AS recipe,p.name,p.code,p.unit,o.quantity::text AS qty,o.total_component_cost::text AS cost,
 o.unit_cost::text AS price,o.status
 FROM production_orders o JOIN bill_of_materials b ON b.id=o.id_bill_of_material
 JOIN products p ON p.id=b.id_product ORDER BY o.created_at DESC,o.order_number`, []action{
		{"bom", "Buat resep", "PRODUCT_CREATE", "code:Kode_resep product:Produk_hasil:product qty:Hasil_per_batch:positive", execute("INSERT INTO bill_of_materials(code,name,id_product,output_quantity) VALUES(@code,@code,@product::uuid,@qty::numeric)")},
		{"line", "Tambah bahan", "PRODUCT_EDIT", "bom:Resep:bom product:Bahan:product qty:Kebutuhan_per_batch:positive", execute(`INSERT INTO bill_of_material_lines(id_bill_of_material,id_component,quantity,line_order) SELECT id,@product::uuid,@qty::numeric,(SELECT count(*) FROM bill_of_material_lines WHERE id_bill_of_material=b.id) FROM bill_of_materials b WHERE id=@bom::uuid AND id_product<>@product::uuid`)},
		{"produce", "Selesaikan produksi", "INVENTORY_ADJUST", "bom:Resep:bom ref:Nomor_pesanan date:Tanggal:date qty:Jumlah_produk:positive", produce},
	}})
}
func stock(ctx context.Context, tx pgx.Tx, id, kind string, qty, cost decimal.Decimal, a pgx.NamedArgs) (decimal.Decimal, error) {
	if !qty.IsPositive() {
		return decimal.Zero, invalid
	}
	if e := openPeriod(ctx, tx, value(a, "date")); e != nil {
		return decimal.Zero, e
	}
	if _, e := tx.Exec(ctx, "INSERT INTO inventory_balances(id_product) VALUES($1) ON CONFLICT DO NOTHING", id); e != nil {
		return decimal.Zero, e
	}
	var q, c, method string
	e := tx.QueryRow(ctx, `SELECT quantity::text,total_cost::text,costing_method FROM inventory_balances b JOIN products p ON p.id=b.id_product WHERE p.id=$1 AND active AND (last_transaction_date IS NULL OR last_transaction_date<=$2::text::date) FOR UPDATE OF b`, id, a["date"]).Scan(&q, &c, &method)
	if e != nil {
		return decimal.Zero, e
	}
	before, total := dec(q), dec(c)
	incoming := kind == "PURCHASE" || kind == "ADJUSTMENT_IN" || kind == "PRODUCTION_IN"
	after := before.Add(qty)
	if !incoming {
		if qty.GreaterThan(before) {
			return decimal.Zero, conflict
		}
		after = before.Sub(qty)
		if method == "FIFO" {
			remaining := qty
			for remaining.IsPositive() {
				var layer, available, unit string
				e = tx.QueryRow(ctx, "SELECT id::text,remaining_quantity::text,unit_cost::text FROM inventory_fifo_layers WHERE id_product=$1 AND remaining_quantity>0 ORDER BY layer_date,created_at,id LIMIT 1 FOR UPDATE", id).Scan(&layer, &available, &unit)
				if e != nil {
					return decimal.Zero, e
				}
				used := decimal.Min(remaining, dec(available))
				remaining = remaining.Sub(used)
				cost = cost.Add(used.Mul(dec(unit)))
				if _, e = tx.Exec(ctx, "UPDATE inventory_fifo_layers SET remaining_quantity=remaining_quantity-$2::text::numeric,fully_consumed=remaining_quantity=$2::text::numeric WHERE id=$1", layer, used.String()); e != nil {
					return decimal.Zero, e
				}
			}
		} else {
			cost = total.Mul(qty).Div(before)
		}
		cost = cost.Round(2)
		if after.IsZero() {
			cost = total
		}
		total = total.Sub(cost)
	} else {
		total = total.Add(cost)
	}
	if total.IsNegative() {
		return decimal.Zero, conflict
	}
	avg := decimal.Zero
	if after.IsPositive() {
		avg = total.DivRound(after, 4)
	}
	unit := cost.DivRound(qty, 4).String()
	var movement string
	e = tx.QueryRow(ctx, `INSERT INTO inventory_transactions(id_product,transaction_type,transaction_date,quantity,unit_cost,total_cost,reference_number,balance_after,total_cost_after,created_by) VALUES($1,$2,$3::text::date,$4::text::numeric,$5::text::numeric,$6::text::numeric,$7,$8::text::numeric,$9::text::numeric,$10) RETURNING id::text`, id, kind, a["date"], qty.String(), unit, cost.String(), a["ref"], after.String(), total.String(), a["actor"]).Scan(&movement)
	if e != nil {
		return decimal.Zero, e
	}
	if incoming && method == "FIFO" {
		if _, e = tx.Exec(ctx, `INSERT INTO inventory_fifo_layers(id_product,id_inventory_transaction,layer_date,original_quantity,remaining_quantity,unit_cost) SELECT id_product,id,transaction_date,quantity,quantity,unit_cost FROM inventory_transactions WHERE id=$1`, movement); e != nil {
			return decimal.Zero, e
		}
	}
	_, e = tx.Exec(ctx, `UPDATE inventory_balances SET quantity=$2::text::numeric,total_cost=$3::text::numeric,average_cost=$4::text::numeric,last_transaction_date=$5::text::date,updated_at=now() WHERE id_product=$1`, id, after.String(), total.String(), avg.String(), a["date"])
	return cost, e
}
func produce(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
	var product, batch string
	if e := tx.QueryRow(ctx, "SELECT id_product::text,output_quantity::text FROM bill_of_materials WHERE id=$1 AND active FOR UPDATE", a["bom"]).Scan(&product, &batch); e != nil {
		return e
	}
	if !dec(batch).IsPositive() {
		return invalid
	}
	lines, e := list(ctx, tx, "SELECT id_component,quantity::text FROM bill_of_material_lines WHERE id_bill_of_material=$1 ORDER BY id_component", a["bom"])
	if e != nil || len(lines) == 0 {
		return invalid
	}
	qty := dec(value(a, "qty"))
	mult := qty.DivRound(dec(batch), 4)
	total := decimal.Zero
	for _, l := range lines {
		cost, err := stock(ctx, tx, l["id_component"].(string), "PRODUCTION_OUT", mult.Mul(dec(l["quantity"].(string))).Round(4), decimal.Zero, a)
		if err != nil {
			return err
		}
		total = total.Add(cost)
	}
	if _, e = stock(ctx, tx, product, "PRODUCTION_IN", qty, total, a); e != nil {
		return e
	}
	a["total"] = total.String()
	a["unit"] = total.DivRound(qty, 4).String()
	return execute(`INSERT INTO production_orders(order_number,id_bill_of_material,quantity,order_date,actual_completion_date,status,total_component_cost,unit_cost,created_by,completed_by) VALUES(@ref,@bom::uuid,@qty::numeric,@date::date,@date::date,'COMPLETED',@total::numeric,@unit::numeric,@actor,@actor)`)(ctx, tx, a)
}
