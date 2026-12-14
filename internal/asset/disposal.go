// Package asset ports Balaka's fixed asset calculations.
package asset

import (
	"errors"
	"github.com/shopspring/decimal"
)

type DisposalType string

const (
	Sold        DisposalType = "SOLD"
	Gifted      DisposalType = "GIFTED"
	WrittenOff  DisposalType = "WRITTEN_OFF"
	Transferred DisposalType = "TRANSFERRED"
)

// Nil fiscal amounts indicate an undetermined value, distinct from zero.
type Effect struct {
	Type                                                DisposalType
	Proceeds, BookValue, GainLoss                       decimal.Decimal
	TaxableIncomeEffect, FiscalCorrection, EstimatedPPN *decimal.Decimal
	Note                                                string
}

func Calculate(kind DisposalType, proceeds, book *decimal.Decimal, ratePercent decimal.Decimal) (Effect, error) {
	if kind == "" {
		return Effect{}, errors.New("Tipe pelepasan wajib diisi")
	}
	if book == nil {
		return Effect{}, errors.New("Nilai buku wajib diisi")
	}
	if kind != Sold && proceeds != nil && !proceeds.IsZero() {
		return Effect{}, errors.New("Hasil penjualan hanya untuk tipe SOLD, bukan " + string(kind))
	}
	zero := decimal.Zero
	e := Effect{Type: kind, BookValue: *book, GainLoss: book.Neg()}
	switch kind {
	case Sold:
		if proceeds == nil || !proceeds.IsPositive() {
			return Effect{}, errors.New("Hasil penjualan wajib diisi dan lebih dari nol")
		}
		e.Proceeds = *proceeds
		e.GainLoss = proceeds.Sub(*book)
		ppn := proceeds.Mul(ratePercent).Shift(-2).Round(2)
		e.EstimatedPPN = &ppn
		e.TaxableIncomeEffect = &e.GainLoss
		e.FiscalCorrection = &zero
		e.Note = saleNote
	case Gifted:
		e.TaxableIncomeEffect = &zero
		correction := *book
		e.FiscalCorrection = &correction
		e.Note = giftNote
	case WrittenOff:
		e.TaxableIncomeEffect = &e.GainLoss
		e.FiscalCorrection = &zero
		e.Note = writeOffNote
	case Transferred:
		e.Note = transferNote
	default:
		return Effect{}, errors.New("Tipe pelepasan tidak dikenal")
	}
	return e, nil
}

const giftNote = "Hibah tidak menghasilkan penerimaan. Seluruh nilai buku menjadi rugi dan tidak dapat dikurangkan, sehingga koreksi fiskal positif sebesar nilai buku (Pasal 9 ayat (1) huruf g UU PPh, belum diverifikasi). PPN atas hibah dihitung dari harga pasar wajar yang tidak tercatat di sini (Pasal 16D UU PPN, belum diverifikasi)."
const writeOffNote = "Nilai buku dibebankan sebagai kerugian (Pasal 11 ayat (7) UU PPh, belum diverifikasi)."
const transferNote = "Perlakuan fiskal pemindahan bergantung pada hubungan para pihak dan dasar pengalihan. Aplikasi tidak menghitungnya; perlu ditinjau konsultan pajak."
const saleNote = "Selisih hasil penjualan dan nilai buku masuk penghasilan kena pajak (Pasal 4 ayat (1) huruf d UU PPh, belum diverifikasi). PPN indikatif berlaku jika perusahaan PKP dan PPN masukan aset pernah dikreditkan (Pasal 16D UU PPN, belum diverifikasi); kendaraan bermotor bekas punya aturan DPP tersendiri. Jurnal pelepasan tidak mencatat PPN."
