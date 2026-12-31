# Panduan Balaka Go

[Ingat Saya dan Sesi & Perangkat](remember-me.md) menjelaskan cara mengingat browser pribadi dan mencabut akses perangkat lain.

Lihat [panduan fitur tambahan](fitur-go.md) untuk login Turnstile, unduhan kode pemulihan MFA, dan sidebar ringkas.

Masuk sebagai administrator untuk mengikuti semua langkah. Hak akses menentukan menu yang terlihat. Gunakan data contoh di basis data uji.

## Pembukuan

- [Bagan Akun](/accounts) memuat akun yang dipakai dalam jurnal. Periksa kode dan jenis akun sebelum mencatat transaksi.
- [Transaksi](/transactions) memuat transaksi yang telah dicatat. Periksa status sebelum membukukan.
  Pilih **Jurnal Manual** untuk mencatat dua baris atau lebih. Pilih akun dan isi salah satu sisi debit atau kredit di setiap baris. Gunakan koma untuk desimal tanpa pemisah ribuan. Setelah selisih nol, pilih **Simpan draf** atau **Simpan dan posting** jika memiliki izin pembukuan.
- [Jurnal umum](/journal-entries) menampilkan hingga 500 baris terbaru yang sudah dibukukan.
- [Rekonsiliasi bank](/bank-reconciliation) digunakan untuk mencocokkan mutasi rekening.
- [Periode fiskal](/fiscal-periods) memuat kontrol penutupan tahun. Periksa saldo sebelum menutup tahun.

## Penjualan dan produksi

- [Daftar Klien](/clients) digunakan untuk mendaftarkan pelanggan dengan kode unik.
- Pilih **Laporan Klien** pada daftar pelanggan atau **Laporan Vendor** pada daftar vendor. Pilih tanggal awal dan akhir lalu klik **Tampilkan**. Saldo awal memperhitungkan transaksi sebelum periode. **Cetak** membuka laporan untuk periode yang sama.
- [Daftar Proyek](/projects) menghubungkan kontrak dengan pelanggan.
- Pada detail proyek aktif, pilih **Termin Pembayaran Baru** setelah menentukan klien. Masukkan nominal tetap atau persentase kontrak. Untuk termin berbasis milestone, pilih **Saat Milestone Selesai** dan milestone terkait. Setelah milestone selesai, pilih **Buat invoice** dan konfirmasi. Draf jatuh tempo 14 hari setelah tanggal penyelesaian.
- [Daftar Invoice](/invoices) menampilkan 20 faktur per halaman. Pilih status, pelanggan, atau proyek, lalu tekan **Tampilkan**. Klik nomor faktur untuk membuka rincian atau **Cetak faktur** untuk menyimpan PDF melalui browser.
- Pilih **Buat invoice**. Isi nomor sendiri atau kosongkan agar sistem memberi nomor bulanan. Cari klien lalu pilih hasil pencarian. Gunakan kolom jumlah untuk nilai tunggal atau **+ Tambah Item** untuk mengisi kuantitas, harga satuan dan tarif pajak. Pilih produk yang memiliki akun pendapatan untuk membuat jurnal saat invoice dikirim.
- Klik **Edit** pada rincian draf untuk memperbarui tanggal, proyek, catatan, dan item. Nomor invoice tetap. Draf dapat dibatalkan atau dihapus.
- **Tandai lunas** hanya mengubah status dan waktu pelunasan. Untuk mencatat jumlah, tanggal, serta referensi pada laporan mutasi, gunakan **Catat pembayaran**.
- Untuk paket jasa TI, daftarkan jasa di **Persediaan → Tambah jasa** dengan akun pendapatan. Pilih produk tersebut ketika membuat faktur atau pilih akun beban ketika membuat tagihan vendor. Buka **Lihat rincian** untuk menandai faktur terkirim atau menyetujui tagihan. Langkah ini membuat jurnal draf jika akun dipetakan dan templat tersedia. Dokumen tanpa pemetaan tetap memakai alur lama tanpa jurnal otomatis.
- Gunakan **Catat pembayaran** untuk mencatat nominal, tanggal, metode, dan referensi. Setelah lunas, dokumen keluar dari laporan umur saldo. Riwayat pembayaran tetap tersedia di rincian dan laporan mutasi.
- [Persediaan](/inventory) menampilkan jumlah dan nilai stok.
- [Produksi](/production-orders) digunakan untuk mendefinisikan resep, menambahkan bahan, lalu menyelesaikan pesanan.

## Penggajian dan pajak

- [Kalkulator BPJS](/bpjs-calculator) menampilkan iuran bulanan perusahaan dan karyawan. Masukkan gaji bruto dalam rupiah utuh dan pilih kelas risiko JKK. Periksa catatan batas upah sebelum menggunakan hasilnya.
- [Kalkulator PPh 21 — Metode TER](/pph21-calculator) menghitung potongan bulanan berdasarkan gaji bruto dan status PTKP. Kedua simulasi tidak menyimpan data penggajian.

- [Karyawan](/employees) memuat identitas karyawan dan gaji pokok. Isi status PTKP sebelum menghitung gaji.
- [Penggajian](/payroll) digunakan untuk menghitung, menyetujui dan membukukan gaji. Perhitungan otomatis tersedia Maret 2024 hingga Februari 2027. Lihat [riwayat karyawan dan impor register aktual](payroll-history.md) untuk migrasi periode lain.
- Januari hingga November memakai tarif efektif rata-rata (TER) berdasarkan status PTKP. Pada Desember, sistem menghitung pajak tahunan dan mengurangi PPh 21 yang sudah dibukukan. Nilai negatif berarti ada kelebihan potong yang dikembalikan kepada karyawan.
- [Kalender pajak](/tax-calendar) mencatat penyelesaian kewajiban dan nomor bukti pelaporan.
- [Pajak](/tax) menyediakan kertas kerja SPT. Pilih tahun untuk meninjau angka sebelum mengunduh Excel. Aplikasi tidak mengirim SPT ke Coretax.
- [Uji mandiri pajak](/reports/self-test) membandingkan jurnal dengan catatan pajak. Simpan alasan selisih per baris. Kosongkan penjelasan dan simpan untuk menghapusnya.

## Laporan dan dokumen

- [Umur Piutang](/reports/aging/receivables) mengelompokkan sisa faktur pelanggan berdasarkan jatuh tempo.
- [Umur Hutang](/reports/aging/payables) menampilkan sisa tagihan per vendor. Lihat aturan tanggal dan rekonsiliasi di bawah.

- [Laporan Laba Rugi](/reports/income-statement) merinci pendapatan dan beban periode terpilih.
- [Neraca](/reports/balance-sheet) menampilkan aset, liabilitas dan ekuitas.
- [Neraca Saldo](/reports/trial-balance) menampilkan saldo debit dan kredit. Periksa kesamaan kedua total.
- [Dokumen bukti](/evidence) menerima PNG atau JPEG hingga 2 MiB untuk transaksi yang sudah dibukukan. Penyimpanan privat harus dikonfigurasi.
- [Keputusan konsultan](/decisions) digunakan untuk mengajukan pertanyaan kepada konsultan. Hanya konsultan yang dapat menjawab.

### Umur piutang dan hutang per tanggal

Pilih tanggal acuan lalu klik **Tampilkan**. Tanpa pilihan, laporan memakai hari ini. Tanggal acuan mencakup seluruh hari tersebut. Versi cetak dan unduhan CSV memakai tanggal terakhir yang ditampilkan. Rincian memuat nomor dokumen, tanggal pengakuan, jatuh tempo, nilai bruto dan sisa per dokumen.

- Dokumen tanpa tautan akrual yang telah dikirim atau disetujui diakui pada tanggal faktur atau tagihan, mengikuti tanggal efektif draf jurnal Balaka. Draf belum diakui. Dokumen bertanggal mundur dapat mengubah periode lama.
- Saldo awal setiap dokumen mencakup pajak. Pembayaran mengurangi saldo sejak tanggal pembayaran. Pelunasan manual menutup sisa setelah pembayaran dan penyesuaian yang efektif sampai hari penandaan lunas. Pembalikan kredit setelahnya dapat membuka kembali saldo. Jika rincian pembayaran sudah mencakup seluruh bruto, laporan mengikuti tanggal pembayaran masing-masing. Pembayaran di muka yang sudah dialokasikan mengurangi saldo paling awal saat dokumen diakui. Uang yang belum dialokasikan dan kelebihan pembayaran tidak mengurangi saldo dokumen lain.
- Dokumen jatuh tempo tepat pada tanggal laporan masuk kolom pertama. Setelahnya, kelompok umur adalah 1–30, 31–60, 61–90 dan lebih dari 90 hari.
- Pembatalan melalui Balaka Go berlaku pada tanggal server basis data. Saat pembatalan, aplikasi menyimpan rincian tanggal dan nominal pembayaran secara terpisah. Draf yang dibatalkan sejak pembaruan ini tidak memicu peringatan riwayat hilang. Dokumen lama yang dibatalkan tanpa riwayat dikecualikan. Pelunasan lama tanpa tanggal dan tanpa rincian yang cukup menyisakan saldo yang belum terbukti lunas. Periksa peringatan riwayat sebelum menggunakan laporan untuk audit. Dokumen yang sudah dihapus sebelum peningkatan tidak dapat direkonstruksi.
- Selisih adalah total terbuka dikurangi saldo akun perusahaan yang dikonfigurasi saat laporan dijalankan. Jurnal terposting mengikuti tanggal transaksi dan filter Neraca Saldo. Piutang memakai debit dikurangi kredit, hutang sebaliknya. Selisih dapat berasal dari jurnal manual, perubahan akun, uang muka, atau perbedaan tanggal posting. Periksa buku besar secara terpisah karena selisih nol tidak menjamin kecocokan per transaksi. Laporan tidak mengubah jurnal.

Untuk migrasi, sertakan dokumen terbuka per pihak beserta tanggal asli dan rincian pembayaran. Saldo awal yang hanya dibukukan di jurnal muncul di sisi buku besar saja. Aplikasi membuat tabel tambahan `balaka_aging_cancellations` dan `balaka_aging_adjustments` saat mulai. Sertakan keduanya dalam backup dan pastikan izin pembuatan tabel tersedia saat upgrade.

Penyesuaian per dokumen tersedia melalui impor basis data oleh administrator. Gunakan `kind` invoice atau bill, UUID dokumen pada `document_id`, referensi unik per dokumen pada `reference`, tanggal efektif pada `effective` dan nominal positif pada `amount`. Nilai `reason` credit (nota kredit) dan write_off (penghapusan) mengurangi saldo, reversal memulihkan jumlah yang sebelumnya dikurangi. Validasi alokasi dan catat jurnal terkait secara terpisah. Jurnal tanpa alokasi tidak otomatis menjadi penyesuaian dokumen.

API sesi web menggunakan `GET /reports/api/aging/receivables?asOfDate=2025-01-31` atau `payables`. Jika akun belum diatur, `Configured` bernilai false dan `Ledger` serta `Difference` bernilai null. Urutan nilai pada `Totals` dan `Rows[].Amounts` mengikuti lima kelompok umur di layar lalu total. Akses memerlukan `REPORT_VIEW`. CSV juga memerlukan `REPORT_EXPORT`.

### Pelunasan akrual dan rekonsiliasi

Gunakan **Pelunasan akrual dan rekonsiliasi** di rincian invoice terkirim atau tagihan disetujui untuk melunasi piutang atau hutang yang sudah dibukukan. **Tandai lunas** dan **Catat pembayaran** pada dokumen yang belum dihubungkan tetap merupakan catatan operasional. Status operasional saja tidak membuktikan bahwa bank atau buku besar sudah berubah.

1. Posting seluruh draf pengakuan dari dokumen, lalu klik **Tautkan pengakuan** dengan nomor transaksi kosong. Jika akrual sudah dibukukan sebelumnya, gunakan dokumen tanpa pemetaan otomatis dan masukkan nomor transaksi pengakuan yang referensinya sama dengan nomor dokumen. Jangan membuat jurnal pengakuan kedua. Jurnal harus seimbang, satu tanggal, dan seluruh bruto harus cocok dengan akun kontrol perusahaan.
2. Tanggal pengakuan mengikuti jurnal yang ditautkan, termasuk untuk laporan umur dan mutasi. Tanggal dokumen menunjukkan waktu penerbitan dan jatuh tempo menentukan kelompok umur. Tanggal pelunasan menentukan periode bank dan potongan. Pilih periode terbuka sejak pengakuan.
3. Periksa **Perlu rekonsiliasi**. Untuk pembayaran lama, pilih catatan terkait, isi tanggal, referensi serta bruto yang sama, dan masukkan nomor jurnal bank yang sudah diposting. Catatan lama tidak diposting ulang. Jika pembayaran mendahului pengakuan, rekonsiliasi uang muka terlebih dahulu. Jika data atau bukti lama tidak memenuhi syarat, minta akuntan memeriksa sumbernya sebelum melanjutkan.
4. Pilih akun kas atau bank aktif, masukkan bruto sebagian atau seluruh sisa dan referensi unik per dokumen. Nomor transaksi bank kosong membuat jurnal baru. Jika transaksi bank sudah dibukukan, wajib isi nomornya. Tanggal, referensi, akun, sisi debit/kredit, dan nominal harus sama persis. Satu transaksi bank hanya bisa ditautkan sekali. Kombinasi akun bank, arah mutasi, tanggal dan referensi harus unik lintas dokumen.
5. Untuk PPh 23, verifikasi bukti secara manual lalu isi nomor bukti, kode objek, dasar pemotongan dan tarif. Tarif yang didukung adalah 2% dan 4% untuk vendor badan tanpa NPWP. Tanpa bukti sah, tunda pelunasan yang dipotong. Aplikasi tidak memverifikasi bukti ke DJP. Contoh bruto Rp600.000 dan dasar Rp600.000 dengan tarif 2% menghasilkan bank Rp588.000 serta kredit pajak pelanggan pada akun 1.1.26 atau hutang pajak vendor pada 2.1.21 sebesar Rp12.000. Pelunasan tidak mengakui ulang pendapatan, beban atau PPN.
6. Cocokkan nilai neto di rekonsiliasi bank dan saldo bruto di laporan umur. Untuk koreksi pilih pembayaran di riwayat, masukkan tanggal pembalikan pada periode terbuka dan alasan. Pembalikan membukukan jurnal lawan dan membuka kembali saldo. Pakai referensi baru untuk pembayaran pengganti. Periksa kembali mutasi bank dan kewajiban perpajakan terkait.

Alur pajak satu langkah untuk penjualan yang belum diakui tetap terpisah. Dokumen dengan penyesuaian historis impor, transaksi satu langkah, atau perubahan akun kontrol setelah penautan memerlukan pemeriksaan manual. Penautan akrual tidak menyediakan pembatalan otomatis atas jurnal pengakuan.

**API sesi web** menggunakan GET dan POST formulir di `/settlements/{invoice|bill}/{uuid}?format=json` dengan cookie sesi dan kolom CSRF `_csrf` untuk POST. Gunakan `action=link` dengan `journal` opsional, `action=pay` dengan `date`, `reference`, `bank` (UUID), `amount`, opsional `journal`, `legacy` (UUID pembayaran lama) serta kelompok `rate`, `base`, `object`, `proof`, atau `action=reverse` dengan `reference`, `date`, `reason`. Kirim ulang pembayaran dengan parameter identik untuk mendapatkan jurnal yang sama. Konflik mengembalikan HTTP 409. Perlu izin lihat dan pelunasan dokumen serta lihat, buat dan posting transaksi. Pemotongan memerlukan TAX_EXPORT dan pembalikan memerlukan TRANSACTION_VOID.

Saat peningkatan, izinkan pembuatan tabel dan indeks PostgreSQL. Sertakan `balaka_accruals` dan `balaka_settlements` dalam backup bersama jurnal dan dokumen.

### Membandingkan laporan keuangan

Buka **Laporan** dan pilih Neraca, Laba Rugi, Arus Kas atau Perubahan Ekuitas.
Isi periode utama, lalu gunakan **Bandingkan tahun sebelumnya** atau pilih kedua tanggal pembanding.
Neraca menunjukkan posisi pada akhir periode. Perubahan selama periode dihitung dari jurnal
yang sudah dibukukan, termasuk kedua tanggal batas. Saldo awal berasal dari semua transaksi
sebelum tanggal awal. Cetak dan unduh menggunakan periode yang sama. Pengguna dengan
izin melihat transaksi dapat membuka nomor transaksi untuk memeriksa jurnal sumber.

Untuk API, tambahkan `compareStart=2024-01-01&compareEnd=2024-12-31` bersama
`startDate=2025-01-01&endDate=2025-12-31`. Hasil pembanding ada di `comparison`.
Gunakan `changes-in-equity` untuk perubahan ekuitas.

**Arus kas langsung** mencakup akun bertanda kas/bank. Tandai setara kas yang sesuai
dalam bagan akun. Setiap transaksi dihitung dari perubahan bersih seluruh akun kas/bank.
Transfer internal murni dan akrual tanpa kas tidak muncul. Penerimaan dan pembayaran
ditampilkan positif sesuai arah aktual, termasuk pengembalian dana dan pembalikan.
Neto adalah penerimaan dikurangi pembayaran.

Kategori mengikuti template. Pelunasan dan pembalikannya masuk operasi. Untuk jurnal
manual, pendapatan dan beban masuk operasi, aset berkode `1.2.*` masuk investasi,
dan ekuitas masuk pendanaan. Jika kategori bercampur atau tidak dikenali, atau terdapat
debit dan kredit kas dengan sisa neto, periksa transaksi **Belum terklasifikasi**.
Selisih adalah saldo akhir dikurangi saldo awal dan tiga kategori neto. Perubahan kas
total tetap mencakup nilai yang belum terklasifikasi. Periksa sumber dan koreksi template
atau jurnal meski selisih nol karena dua transaksi dapat saling mengimbangi.

**Perubahan ekuitas** memisahkan laba yang belum ditutup dan transfer penutupan
agar laba tidak dihitung dua kali. Referensi berawalan `PPA-` menandai koreksi
periode lalu pada ekuitas. Jika perubahan ekuitas sama dengan perubahan kas,
kenaikan dianggap setoran dan penurunan dianggap distribusi. Mutasi lain masuk
perubahan lainnya. Tinjau konvensi ini terhadap bagan akun dan kebijakan entitas.

Contoh uji dengan kas dan modal awal Rp1.000.000 menghasilkan operasi Rp300.000,
investasi −Rp100.000 dan pendanaan Rp350.000. Transfer internal Rp150.000 tidak
mengubah kas akhir Rp1.550.000. Ekuitas akhir Rp1.650.000 tetap sama setelah
penutupan. Tahun berikutnya, rugi akrual Rp50,25 dan koreksi positif Rp10,75
menghasilkan ekuitas Rp1.649.960,50 tanpa mengubah kas.

### Rekonsiliasi PPh 23 dari jurnal migrasi

1. Isi **Pengaturan → Profil perusahaan → NPWP perusahaan** sesuai bukti potong (15 atau 16 digit). Jika kosong, sistem memakai `tax_id` lama jika tersedia.
2. Buka **Pajak → Kertas kerja SPT** untuk tahun yang akan diperiksa. Bandingkan mutasi neto akun `1.1.26` dengan kredit PPh 23. Periksa setiap jurnal bertanda **Belum diverifikasi**, termasuk jika selisih total nol. Jangan mengulang pelunasan penjualan.
3. Pada **Pajak → Tautkan bukti potong PPh 23 ke jurnal**, pilih jurnal yang sudah dibukukan. Isi nomor bukti, tanggal, NPWP penerima dan nominal. Nominal harus sama dengan debit neto PPh 23. Status awal `PENDING` belum menambah kredit.
4. Buka **Verifikasi atau batalkan kredit PPh 23**. Cocokkan dokumen asli, pemotong, penerima, nominal dan tahun kelayakan. Catat dasar keputusan dan referensi arsip. Pilih `VERIFIED` untuk mengakui kredit atau `REJECTED` untuk menolak. Gunakan `REVERSED` untuk mencabut verifikasi. Perubahan ini tidak memposting atau membalik jurnal. Sistem mencatat pengguna dan waktu tindakan. Penautan dan peninjauan memerlukan izin melihat laporan pajak dan transaksi serta mengelola audit pajak.
5. Buka kembali SPT dan unduh Excel. Contoh piutang Rp1.000.000 yang diakui Desember 2024 dan dilunasi Februari 2025 dengan bank Rp980.000 serta bukti Rp20.000 menghasilkan kredit Rp20.000 pada 2025 setelah verifikasi. Pendapatan tetap di 2024.

Verifikasi merupakan pemeriksaan oleh pengguna, tanpa validasi otomatis ke DJP. Satu jurnal mendukung satu bukti aktif untuk seluruh debit neto dan tahun bukti harus sama dengan tahun jurnal. Untuk bukti gabungan atau lintas tahun, lakukan penelaahan terpisah. Bukti yang sama pada jurnal yang sama tidak dapat diajukan ulang setelah penolakan atau pencabutan. Pembayaran invoice bawaan dan pembalikannya didahulukan. Jika NPWP, nominal atau status jurnal berubah, periksa kembali catatan yang dikecualikan.

Saat upgrade, izinkan pembuatan tabel serta indeks dan sertakan `balaka_pph23_credits` dalam backup PostgreSQL. Versi lama mengabaikan tautan ini saat menghitung SPT.

### Regional & Format Angka

Buka **Pengaturan → Regional & Format Angka** (`/settings/regional`). Hak `SETTINGS_VIEW` memberi akses baca. Untuk menyimpan perubahan, pengguna juga memerlukan `SETTINGS_EDIT`. Format berlaku bagi seluruh pengguna perusahaan setelah halaman dimuat ulang.

1. Pilih Indonesia, Amerika Serikat, Prancis, spasi dan titik, Swiss, India atau Mesir. Pilihan India memakai kelompok dua digit setelah kelompok terakhir, misalnya `12,34,567.89`. Mesir memakai digit Arab.
2. Sesuaikan pemisah ribuan dan desimal. Keduanya harus berbeda. Pilih 0–4 desimal untuk nominal, tampilan nol, gaya negatif, warna merah dan letak simbol Rp.
3. Periksa pratinjau positif, negatif, nol dan piutang sebelum menyimpan. Untuk menampilkan piutang dan hutang dashboard dalam juta dengan satu desimal, aktifkan opsi ringkas.
4. Klik **Simpan format**. **Batalkan perubahan** mengembalikan pilihan terakhir yang tersimpan.

Format awal Indonesia menampilkan `Rp 1.234.567,89`, `Rp (1.234,50)` dan `Rp 0`. Desimal disembunyikan jika seluruhnya nol. Simbol Rp tetap mewakili rupiah meski letaknya diubah. Kolom yang sudah berlabel mata uang dapat hanya menampilkan nominal.

Format memengaruhi tampilan dan laporan cetak, termasuk laporan keuangan PDF dan Excel. Kuantitas, tarif dan biaya satuan persediaan mempertahankan presisi sesuai jenis data. Kolom input numerik bawaan mengikuti browser. Nilai yang disimpan, perhitungan, kode akun, tanggal, JSON API, CSV untuk pertukaran data dan konfigurasi impor rekening koran tidak berubah.

Saat upgrade, berikan izin membuat tabel PostgreSQL `balaka_regional` dan sertakan tabel ini dalam backup. Tidak diperlukan variabel lingkungan tambahan.
