# Fitur tambahan Balaka Go

Panduan ini membandingkan Balaka Go pada cabang main dengan [Balaka Java pada revisi f06fd53](https://github.com/afrimadonidinata/balaka/tree/f06fd53032ec0b2cbab43089ee973b5fbba15d14). Pembukuan, laporan, hak akses, MFA TOTP, kode pemulihan dan navigasi berkelompok sudah ada di Java. [Panduan pengguna](manual.md) menjelaskan pekerjaan sehari-hari. [Inventaris pengujian](../PARITY.md) mencatat kemajuan porting.

## Setelah v0.5.0

Browser pribadi yang diingat setelah verifikasi MFA dapat kembali ke dashboard tanpa memasukkan TOTP lagi. Pengaturan sensitif tetap memerlukan login ulang. Lihat [langkah upgrade Ingat Saya](remember-me.md#upgrade-dari-v050).

## Yang berubah di v0.5.0

Administrator dapat mengelola [Turnstile](#perlindungan-login-cloudflare-turnstile) tanpa restart. Bagan akun mendukung hierarki yang bisa dibuka dan ditutup. Dasbor menampilkan saldo per akun kas dan bank, sedangkan laporan arus kas menampilkan saldo akhir.

## Yang berubah di v0.4.0

[Ingat Saya dan Sesi & Perangkat](remember-me.md) memungkinkan pengguna mengingat browser pribadi selama tujuh hari secara bawaan dan mencabut akses dari **Pengaturan → Sesi & Perangkat**. Batas sesi tetap 30 menit. Hingga v0.5.0, akun dengan MFA masih memerlukan kode saat memulihkan sesi.

## Yang berubah di v0.3.3

### Sidebar ringkas

Pada layar desktop lebih lebar dari 900 piksel, klik **Ciutkan sidebar** di bilah atas. Arahkan kursor ke ikon atau pilih dengan Tab untuk membaca nama menu. Klik ikon grup untuk membuka panel di sebelah kanan, lalu klik tujuan. Panel panjang bisa digulir. Tekan Escape atau klik di luar panel untuk menutupnya.

Klik **Perluas sidebar** untuk menampilkan label lagi. Browser menyimpan pilihan ini secara lokal jika penyimpanan diizinkan. Di ponsel, gunakan **Buka menu**. Hak akses tetap menentukan menu yang tersedia.

### Unduh kode pemulihan MFA

Setelah mengaktifkan MFA atau membuat ulang kode melalui **Akun Saya → MFA**, pilih **Unduh kode pemulihan (.txt)** sebelum meninggalkan layar. Browser membuat `balaka-kode-pemulihan.txt` dari sepuluh kode yang tampil, satu per baris. Aplikasi tidak menyimpan salinan file di server.

File berupa teks biasa. Pindahkan ke penyimpanan terenkripsi, hapus salinan di folder unduhan dan jangan lampirkan file dalam tiket UAT. Setiap kode hanya berlaku sekali. Jika membuat ulang kode, ganti cadangan lama karena seluruh kode sebelumnya tidak berlaku lagi.

## Perlindungan login Cloudflare Turnstile

Halaman pengaturan ini tersedia mulai v0.5.0. Pada v0.4.0, pengelola masih menggunakan kedua variabel lingkungan Turnstile.

Jika diaktifkan, selesaikan verifikasi di `/login` sebelum memilih **Masuk** atau tombol SSO. Aktifkan JavaScript dan izinkan pemuatan dari `challenges.cloudflare.com`. MFA tetap berlaku. Bila widget gagal, muat ulang halaman. Jika masalah berlanjut, hubungi pengelola tanpa membagikan kata sandi atau kode MFA.

Administrator dapat mengatur proteksi seluruh instalasi melalui **Pengaturan → Keamanan Login** (`/settings/security`). Sesi dari Ingat Saya memerlukan login ulang.

1. Daftarkan hostname publik di Cloudflare dan pastikan `APP_BASE_URL` sesuai dengan origin HTTPS.
2. Masukkan site key dan secret key, centang **Wajibkan verifikasi Turnstile saat login**, lalu simpan. Gunakan pasangan kunci untuk widget yang sama.
3. Buka jendela privat dan uji setiap metode login sebelum menutup sesi admin. Jika verifikasi Cloudflare tidak tersedia, login lokal dan SSO sama-sama ditolak.
4. Untuk menonaktifkan proteksi, hilangkan centang dan simpan. Kunci tetap tersimpan. Untuk merotasi secret, masukkan nilai baru. Kolom kosong mempertahankan secret lama selama site key tidak berubah.

Perubahan berlaku tanpa restart. PostgreSQL menyimpan secret dalam bentuk terenkripsi dengan `APP_ENCRYPTION_KEY`. Pada upgrade, pasangan kunci lama dari env diimpor hanya saat tabel pengaturan pertama kali dibuat. Lihat [panduan Compose](uat.md#cloudflare-turnstile) atau [Kubernetes](uat-kubernetes.md#cloudflare-turnstile).

## Fitur Go dari rilis sebelumnya

| Versi UAT | Fitur dan cara menggunakan |
| --- | --- |
| v0.2.0 | [SSO OpenID Connect](sso.md) mendukung mode lokal, hibrida, dan khusus SSO. Mulai dengan mode hibrida dan tautkan identitas yang telah diverifikasi ke akun lokal. |
| v0.3.0 | [Penyimpanan unggahan terenkripsi](storage.md) mendukung direktori lokal, S3 dan layanan kompatibel seperti MinIO atau R2, serta GCS. UAT menggunakan MinIO dan emulator GCS. [Validasi cloud asli](https://github.com/afrimadonidinata/balaka-go/issues/115) dicatat terpisah. |
| v0.3.1 | [Setup otomatis](uat.md) dengan `APP_SETUP_ENABLED=auto` membuka wizard untuk instalasi baru. PostgreSQL menyimpan status selesai sehingga wizard tetap tertutup setelah restart. Batasi akses hingga admin pertama dibuat. |
| v0.3.2 | Layout mengikuti struktur Java. Layar autentikasi terpisah dari navigasi aplikasi. Dashboard menampilkan ringkasan saldo serta tombol Transaksi Cepat bagi pengguna yang berwenang. |

## Uji setelah upgrade ke v0.5.0

Gunakan image `ghcr.io/afrimadonidinata/balaka-go:0.5.0` untuk Linux amd64. Saat pertama kali dijalankan, aplikasi membuat tabel `balaka_login_security`. Pertahankan kedua kunci Turnstile lama untuk impor awal jika proteksi sudah aktif. Saat Ingat Saya aktif, aplikasi membuat tabel PostgreSQL `balaka_remember` dan indeksnya secara otomatis. Pastikan akun database memiliki izin tersebut. Pertahankan kunci enkripsi, database dan penyimpanan. Ikuti langkah backup dan upgrade [Compose](uat.md) atau [Kubernetes](uat-kubernetes.md). Jangan menjalankan ulang inisialisasi database.

1. Dengan akun uji, buka submenu terbawah, pilih tujuan, lalu muat ulang. Pastikan sidebar tetap ringkas dan menu seluler tetap lengkap sesuai peran.
2. Aktifkan MFA pada akun uji. Cocokkan isi file dengan layar, lalu coba satu kode dua kali. Hanya percobaan pertama yang boleh berhasil.
3. Jika memakai Turnstile, uji dengan domain asli dan setiap metode login yang diaktifkan. Pastikan login ditolak saat widget diblokir, lalu pulihkan akses widget dan pastikan login berhasil.
4. Ikuti [uji dua browser](remember-me.md#uji-penerimaan) untuk memeriksa pemulihan sesi dan pencabutan akses.
5. Jika kembali ke v0.4.0, pasang kembali kedua variabel Turnstile agar login tetap terlindungi.
6. Jika kembali ke v0.3.3, fitur Ingat Saya tidak tersedia. Tinjau izin perangkat yang tersimpan sebelum mengaktifkannya kembali.
