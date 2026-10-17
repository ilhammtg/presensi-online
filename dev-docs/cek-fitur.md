KONTEKS
Sistem presensi kampus berbasis QR (web + aplikasi mobile). Role: administrator,
admin prodi, dosen, mahasiswa. Dosen membuka sesi per kelas dan QR dinamis
digenerate. Mahasiswa scan QR dari card mata kuliah; server memvalidasi token,
sesi, enrollment, dan radius gedung. Riwayat tampil sebagai 16 kotak status
per pertemuan. Data kelas/mahasiswa dari simulasi API SIAKAD.

LANGKAH 0 - PEMETAAN
Deteksi stack (backend, web, mobile). Petakan file-file yang menangani: scan,
endpoint presensi, pembuatan QR, validasi radius, dan status presensi.
Tulis ringkasan pemetaan sebelum mengubah apa pun.

LANGKAH 1 - BUG UTAMA: tombol scan tidak berfungsi dan tidak ada feedback
Telusuri alur ini dan temukan titik putusnya:
tombol -> kamera -> deteksi QR -> parse payload -> request API -> respons -> UI.
Periksa khususnya:
- Izin kamera, secure context (HTTPS), inisialisasi dan lifecycle scanner.
- Callback deteksi terpasang dan terpanggil; flag "sedang memproses" selalu
  direset (gunakan finally).
- Format isi QR yang dibuat web dosen vs yang di-parse aplikasi mahasiswa.
- try/catch yang menelan error tanpa menampilkan apa pun.
- Base URL API, cleartext/HTTP diblokir, CORS, header Authorization, token expired.
- Respons non-200 dibaca dan ditampilkan; tidak hanya status 200.
- Setelah sukses, state/UI di-refresh (kotak status dan card).

PERBAIKAN YANG WAJIB (feedback ke pengguna)
Setiap scan harus selalu berakhir dengan pesan yang terlihat:
- State: loading saat memproses, sukses, gagal. Tombol dinonaktifkan saat loading.
- Server mengembalikan kode error yang konsisten, klien memetakan ke pesan
  bahasa Indonesia yang jelas:
  QR_INVALID, QR_EXPIRED, SESSION_NOT_OPEN, NOT_ENROLLED, ALREADY_ATTENDED,
  OUT_OF_RADIUS, LOCATION_UNAVAILABLE (akurasi GPS buruk), DEVICE_NOT_APPROVED,
  UNAUTHENTICATED, NETWORK_ERROR, SERVER_ERROR.
- Izin kamera ditolak dan lokasi ditolak punya pesan sendiri dengan petunjuk
  cara mengaktifkannya.
- Tidak boleh ada error yang hanya masuk ke console.
- Log error di server untuk setiap scan yang ditolak (alasan, session_id,
  student_id, tanpa data sensitif berlebihan).

LANGKAH 2 - AUDIT BAGIAN LAIN
Periksa dan laporkan apakah sudah sesuai. Untuk tiap temuan sebutkan:
tingkat keparahan (kritis/tinggi/sedang/rendah), file dan baris, penjelasan,
dan perbaikan yang diusulkan.

A. Validasi scan di server (bukan hanya di klien)
   - Urutan: token valid dan belum kedaluwarsa -> sesi OPEN -> mahasiswa
     terdaftar di kelas -> belum presensi -> lokasi dalam radius.
   - Constraint UNIQUE (session_id, student_id); scan ganda/cepat tidak
     menghasilkan duplikat maupun error 500.
   - Waktu memakai jam server; zona waktu server, DB, dan app konsisten.
B. Geofence
   - Haversine, satuan meter, urutan lat/lng benar.
   - Tolak akurasi GPS buruk (ambang dapat dikonfigurasi).
   - Radius per gedung terbaca benar, perubahan oleh admin berlaku, gedung atau
     ruangan tanpa koordinat ditangani (tidak crash, tidak lolos tanpa cek).
C. Status presensi
   - "Belum presensi" selama sesi terbuka berbeda dari "alpa".
   - Saat sesi ditutup (manual atau auto-close), mahasiswa tanpa record
     otomatis menjadi alpa.
   - Batas telat dihitung dari opened_at sesi di server.
   - Izin/sakit oleh dosen: bisa diubah, tercatat di audit log (siapa, kapan,
     status lama -> baru), tidak membuat record ganda.
D. Sesi dan QR
   - Hanya satu sesi OPEN per kelas; auto-close sesuai jam selesai.
   - Token QR berganti berkala, token lama ditolak.
   - Layar QR dosen tetap jalan saat koneksi putus lalu tersambung kembali.
E. Hak akses (uji dengan memanggil API langsung)
   - Mahasiswa tidak bisa mengakses data mahasiswa lain (cek IDOR).
   - Dosen hanya bisa mengelola kelas yang ia ampu.
   - Admin prodi hanya melihat data prodinya.
   - Endpoint admin menolak token role lain.
F. Data dan sinkronisasi
   - Sinkronisasi simulasi SIAKAD memakai transaksi dan upsert berdasarkan
     kunci unik (NPM, NIDN, kode matkul).
   - KRS berubah di tengah semester ditangani (tambah/batal).
   - Jika ada import CSV: ada preview dan validasi, laporan baris error.
G. UI
   - 16 kotak status punya legenda dan tidak hanya mengandalkan warna
     (tambahkan huruf atau ikon); kotak pertemuan yang belum berlangsung
     berbeda tampilannya.
   - Daftar mahasiswa di sisi dosen ter-update real-time.
   - Card dosen dan mahasiswa menampilkan field yang benar
     (nama matkul, jam, unit/dosen, ruangan, SKS).
H. Keamanan dan produksi
   - Rate limit pada login dan endpoint scan; password di-hash.
   - Secret/API key tidak ada di repositori atau bundle klien.
   - Konfigurasi terpisah antara dev dan production (base URL, mode debug).
   - Backup DB dan logging error tersedia.

ATURAN KERJA
1. Kerjakan LANGKAH 0 dan 1 dulu, perbaiki, lalu jelaskan akar masalah scan
   dan cara mengujinya.
2. Setelah itu, hasilkan laporan audit LANGKAH 2 diurutkan dari keparahan
   tertinggi. Perbaiki otomatis hanya temuan kritis/tinggi yang risikonya
   kecil; sisanya minta konfirmasi.
3. Jangan mengubah skema database atau kontrak API tanpa konfirmasi; jika
   perlu, tunjukkan migrasi dan dampaknya terlebih dahulu.
4. Tambahkan tes untuk perbaikan penting (validasi scan, unique constraint,
   geofence, pembuatan alpa saat sesi ditutup).
5. Jangan menebak. Jika sesuatu tidak bisa diverifikasi dari kode, tandai
   sebagai "perlu dicek manual" beserta langkah mengujinya.



Prioritas pengecekan tambahan:
- Flutter: AndroidManifest (INTERNET di manifest utama, CAMERA, LOCATION),
  Info.plist iOS, base URL (10.0.2.2 / IP LAN, bukan localhost),
  cleartext HTTP, penanganan izin kamera dan lokasi, pola try/catch/finally,
  cek mounted setelah await, serta uji di build release (flutter run --release).
- Vue: format payload QR identik dengan yang di-parse Flutter, interval refresh
  QR dan cleanup di onUnmounted, VITE_API_URL, CORS, reconnect WebSocket.