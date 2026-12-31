# Penggajian historis

Buka **Penggajian → Riwayat dan impor payroll**. Gunakan hanya satu perusahaan per basis data. Cadangkan database dan penyimpanan lampiran sebelum migrasi. Saat startup aplikasi memerlukan izin membuat tabel `balaka_pay_profiles` dan `balaka_pay_sources`. Sertakan keduanya dalam backup.

## Menghitung berdasarkan riwayat

1. Di Karyawan, isi tanggal masuk dan tambahkan gaji pokok dengan tanggal berlaku untuk setiap perubahan. Simpan baris baru saat ada kenaikan. Jangan menimpa baris lama.
2. Di Penggajian, pilih **Simpan profil**. Masukkan PTKP, risiko JKK dan natura bulanan sejak awal periode yang direkonstruksi. Tambahkan profil baru untuk setiap perubahan. Satu profil per karyawan per tanggal. Sebelum profil pertama, aplikasi memakai PTKP kartu karyawan dan kelas risiko pada formulir. Periksa data awal ini sebelum menghitung. Natura satu kali pada formulir ditambahkan ke natura bulanan.
3. Gunakan **Catat akhir masa kerja** untuk tanggal terakhir yang sudah lewat. Perubahan profil dan akhir masa kerja memerlukan EMPLOYEE_EDIT dan PAYROLL_CREATE. Karyawan nonaktif dengan tanggal keluar tetap masuk bulan yang beririsan dengan masa kerjanya. Karyawan nonaktif tanpa tanggal keluar tidak disertakan otomatis.
4. Hitung, tinjau, setujui dan posting. Sistem memakai gaji dan profil terakhir yang berlaku hingga akhir bulan atau hari terakhir bekerja. Sistem tidak memprorata perubahan di tengah bulan. Untuk prorata, skema tunjangan lain, atau perhitungan final khusus, gunakan register aktual. Penghitungan ulang tambahan mempertahankan gaji dasar, PTKP, risiko dan natura dari rincian hasil perhitungan baru. Payroll yang sudah diposting tidak bisa dihitung ulang.

### Cakupan tarif

Perhitungan otomatis memakai TER PPh 21 berdasarkan PP 58/2023 dan PMK 168/2023, dengan rekonsiliasi Desember. Periksa kelengkapan periode sebelumnya sebelum menghitung Desember. Acuan BPJS adalah Perpres 82/2018 beserta perubahan untuk kesehatan, PP 44/2015 untuk JKK dan JKM, PP 46/2015 untuk JHT, serta PP 45/2015 pasal 29 untuk penyesuaian plafon JP. Nilai plafon mengikuti tabel bawaan di [paycalc.go](../internal/web/paycalc.go). Rincian menyimpan identitas versi TER dan bulan awal plafon JP.

| Periode penggajian | Plafon JP bulanan |
| --- | ---: |
| Maret 2024 – Februari 2025 | Rp10.042.300 |
| Maret 2025 – Februari 2026 | Rp10.547.400 |
| Maret 2026 – Februari 2027 | Rp11.086.300 |

Di luar rentang tersebut gunakan angka aktual. Perbarui tabel dan batas dukungan sesudah memverifikasi tarif periode baru. Jangan menerapkan tarif terakhir secara otomatis.

## Menautkan angka aktual tanpa menghitung ulang

Gunakan jurnal yang sudah diposting, termasuk jurnal manual hasil migrasi. Penautan hanya menambahkan catatan payroll. Saldo buku besar tidak berubah. Jangan membuat jurnal baru jika sudah ada jurnal padanannya.

1. Cocokkan dokumen sumber secara independen. Lampirkan bukti yang telah disamarkan ke transaksi. Gunakan ringkasan tanpa identitas atau gaji individu karena pembaca lampiran dapat berbeda dari petugas payroll. Simpan dokumen asli di arsip terbatas. Isikan nomor transaksi dan SHA-256 berkas lampiran (64 karakter heksadesimal kecil). Aplikasi mencocokkan hash dengan metadata lampiran aktif pada transaksi. Pemeriksaan keaslian dokumen tetap tanggung jawab pemeriksa.
2. **Register** memerlukan PAYROLL_VIEW, PAYROLL_CREATE, PAYROLL_APPROVE dan PAYROLL_POST. Pilih bulan jurnal dan dua akun beban berbeda untuk gaji bruto serta BPJS perusahaan. Kredit harus sesuai utang neto 2.1.10, BPJS gabungan 2.1.13 dan PPh 21 2.1.20. Jurnal dengan pembagian akun lain perlu direkonsiliasi terpisah.
3. Tempel CSV tanpa judul, satu baris per kode karyawan, untuk seluruh register satu bulan. Gunakan titik desimal, tanpa pemisah ribuan. Isi nol hanya jika benar-benar nihil. Jangan mengisi nol untuk pajak yang belum diketahui.

```csv
OLD,TK_0,1,1000,0,0,0,40,20,0,0,0,0,0,0,80,1000,100,900
```

Urutan kolom adalah kode karyawan, PTKP, kelas JKK, pokok, bonus, THR, natura, kesehatan perusahaan dan karyawan, JKK, JKM, JHT perusahaan dan karyawan, JP perusahaan dan karyawan, PPh 21, bruto, potongan, neto. Bruto sama dengan pokok ditambah bonus dan THR. Potongan sama dengan iuran karyawan ditambah PPh 21. Neto sama dengan bruto dikurangi potongan. Nilai negatif dan komponen di luar format ini tidak didukung.

4. Pilih **Periksa tanpa menyimpan**. Bila berhasil, kirim kembali data yang sama dengan **Simpan dan tautkan**. Kedua tindakan memeriksa seluruh baris dan jurnal. Periode, jurnal dan bukti tidak boleh digunakan dua kali. Aplikasi merekam petugas, waktu, jenis, hash dan referensi jurnal.
5. **Pembayaran** memerlukan PAYROLL_VIEW dan PAYROLL_POST. Tautkan setiap pembayaran secara terpisah dengan bukti masing-masing. Pilih periode, kewajiban, jumlah dan bank. Debit kewajiban dan kredit bank harus cocok persis. Tanggal mengikuti jurnal bank. Pembayaran gaji tidak menandai PPh 21 sebagai disetor.
6. Periksa sisa gaji di Penggajian dan GET `/api/payroll/reconciliation/2024-12` dengan izin PAYROLL_VIEW dan cakupan `tax-export:read`. Untuk utang neto 900 pada Desember dan pembayaran 400 Januari berikutnya, `remainingAtYearEnd` tetap 900 dan `remainingNet` menjadi 500. Bandingkan dengan buku besar setelah tutup tahun.
