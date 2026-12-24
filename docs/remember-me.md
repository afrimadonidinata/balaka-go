# Ingat Saya dan Sesi & Perangkat

## Pengguna

Pada halaman login, centang **Ingat Saya** hanya di perangkat pribadi. Pilihan ini berlaku untuk login dengan password. Penyedia SSO mengelola sendiri sesi login SSO. Pilihan ini tidak tersedia dalam mode khusus SSO.

Secara default, aktifkan MFA melalui **Akun Saya → MFA** sebelum memilih Ingat Saya. Jika akun wajib mendaftarkan MFA saat masuk, selesaikan pendaftaran. Jika MFA bersifat opsional dan belum aktif, login biasa tetap berhasil tetapi browser tidak diingat dengan konfigurasi bawaan.

Setelah sesi berakhir atau aplikasi dimulai ulang, buka kembali beranda. Setelah login awal berhasil dengan MFA, browser yang masih diingat langsung membuka dashboard tanpa meminta password atau TOTP lagi. Siapa pun yang memiliki akses ke profil browser tersebut bisa membuka dashboard. Jangan gunakan fitur ini pada perangkat bersama. Ingat Saya tidak memperpanjang batas sesi 30 menit. Masa ingat dihitung sejak login awal dan tidak diperpanjang oleh kunjungan berikutnya.

Buka **Pengaturan → Sesi & Perangkat** di `/settings/sessions`. Setiap entri menunjukkan browser, waktu dalam UTC, status sesi dan batas waktu sesi atau izin Ingat Saya. Nama browser berasal dari informasi yang dikirim browser dan dapat sama pada beberapa perangkat. Sesi biasa yang ditutup tanpa logout masih dapat terdaftar sampai kedaluwarsa.

- Pilih **Cabut akses** pada perangkat lain untuk mengakhiri sesinya dan menghapus izin Ingat Saya. Permintaan berikutnya dari perangkat itu memerlukan login baru.
- Pilih **Keluar dari perangkat ini** atau **Keluar** untuk menghapus akses di browser saat ini. Menutup tab tidak sama dengan logout.
- Setelah login otomatis, masuk kembali dengan kredensial untuk mencabut perangkat lain atau membuka pengaturan sensitif seperti password, MFA, identitas SSO, pengguna dan perangkat API. Kembali ke menu yang dituju setelah berhasil login.
- Mengubah atau mereset password, mengubah status MFA atau menonaktifkan akun membatalkan izin lama. Perangkat API dikelola terpisah melalui **Akun Saya → Perangkat API**.

## Upgrade dari v0.5.0

Pada v0.5.0 dan versi sebelumnya, pemulihan sesi masih meminta kode MFA. Saat versi baru dijalankan dengan Ingat Saya aktif, aplikasi menambahkan kolom `mfa_verified` ke `balaka_remember`. Pastikan role PostgreSQL dapat mengubah tabel tersebut. Izin lama belum memiliki bukti verifikasi. Pengguna dengan MFA perlu login ulang sekali, mencentang **Ingat Saya**, lalu menyelesaikan verifikasi. Tidak ada perubahan variabel lingkungan.

## Konfigurasi operator

Fitur ini tersedia mulai v0.4.0. Konfigurasi berikut berlaku untuk proses aplikasi, layanan Compose dan Deployment Kubernetes.

| Variabel | Bawaan | Arti |
| --- | --- | --- |
| `APP_REMEMBER_ME_ENABLED` | `true` | Tampilkan pilihan pada login lokal dan izinkan pemulihan sesi. |
| `APP_REMEMBER_ME_DURATION` | `168h` | Tujuh hari. Gunakan durasi Go dalam kelipatan detik, antara `1s` dan `720h` (30 hari). |
| `APP_REMEMBER_ME_REQUIRE_MFA` | `true` | Hanya ingat akun yang sudah menyelesaikan MFA. Nilai `false` juga mengizinkan akun tanpa MFA jika kebijakan peran membolehkannya. MFA yang aktif tetap diperiksa saat login awal. |

Gunakan HTTPS. Cookie persisten memakai Secure, HttpOnly, SameSite=Lax dan awalan __Host-. Token acak diganti setiap pemakaian. PostgreSQL hanya menyimpan hash token, identitas akun dan metadata perangkat. Cookie sesi biasa mengikuti masa hidup browser, yang dapat memulihkan cookie saat fitur pemulihan tab aktif.

Saat fitur pertama kali diaktifkan, aplikasi membuat tabel tambahan `balaka_remember` dan indeksnya secara otomatis. Beri akun database izin membuat tabel dan indeks. Jangan mengulang inisialisasi database. Sesi web biasa tetap di memori satu proses. Pertahankan satu replika. Setelah restart, hanya token persisten yang dapat memulai sesi baru.

Untuk menonaktifkan fitur, ubah `APP_REMEMBER_ME_ENABLED=false` dan buat ulang container atau lakukan rollout Deployment. Sebelum mengaktifkan kembali setelah insiden atau memulihkan backup, hapus izin lama dengan `DELETE FROM balaka_remember;` pada database yang benar jika tabel sudah ada. Lakukan saat aplikasi dihentikan. Semua perangkat yang diingat harus login ulang.

## Uji penerimaan

1. Gunakan dua profil browser terpisah dan akun uji dengan MFA. Centang Ingat Saya hanya pada profil pertama.
2. Setelah kedua profil login, periksa daftar perangkat dan penanda perangkat saat ini. Mulai ulang aplikasi dan buka beranda. Profil pertama harus langsung menampilkan dashboard tanpa meminta password atau TOTP. Profil kedua harus meminta password dan MFA. Di profil pertama, buka pengaturan MFA dan pastikan aplikasi meminta login ulang.
3. Masuk kembali di profil kedua dan cabut akses profil pertama. Pastikan profil pertama tidak dapat membuka dashboard atau memulihkan akses setelah browser dibuka ulang.
4. Ulangi dengan logout dan perubahan password. Pastikan perangkat lama tidak dapat masuk otomatis.
