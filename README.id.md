# OpenMux

**Ruang kerja perintah modern untuk Termux.** OpenMux menggantikan prompt Termux yang polos dengan layar yang bersih
dan ramah sentuhan: output langsung, riwayat dan saran perintah, template perintah, tema, banner ASCII, dan panel
GitHub yang sederhana untuk orang yang belum pernah memakai git.

Versi **1.0.0_STABLE** · Bahasa: English, Bahasa Indonesia, 中文 · [Read in English](README.md)

---

## Daftar isi

1. [Fitur](#fitur)
2. [Kebutuhan](#kebutuhan)
3. [Instalasi](#instalasi)
4. [Jadikan OpenMux layar utama Termux](#jadikan-openmux-layar-utama-termux)
5. [Mulai cepat](#mulai-cepat)
6. [Pintasan keyboard](#pintasan-keyboard)
7. [Perintah bawaan](#perintah-bawaan)
8. [Panduan pengaturan](#panduan-pengaturan)
9. [Panduan GitHub untuk pemula](#panduan-github-untuk-pemula)
10. [Template perintah](#template-perintah)
11. [Lokasi penyimpanan](#lokasi-penyimpanan)
12. [Keterbatasan](#keterbatasan)
13. [Pemecahan masalah](#pemecahan-masalah)
14. [Uninstall](#uninstall)
15. [Build dari source](#build-dari-source)
16. [Keamanan dan privasi](#keamanan-dan-privasi)
17. [Lisensi](#lisensi)

---

## Fitur

- **Output langsung.** Hasil perintah muncul saat dihasilkan. `pkg upgrade`, `git clone`, dan sejenisnya berjalan
  *di dalam* OpenMux, dan Anda bisa menjawab pertanyaannya (misalnya `[Y/n]`) langsung di kolom input.
- **Kartu, bukan tembok teks.** Setiap perintah menjadi kartu berisi status, waktu, dan durasi.
- **Input pintar.** Saran abu-abu dari riwayat dan perintah terpasang, pelengkapan path dengan `Tab`, saran "maksud
  Anda…" untuk salah ketik (ketik `fix` untuk menjalankan perintah yang sudah dibetulkan), serta `!!` / `!N` untuk
  mengulang perintah.
- **Ikon file untuk `ls`.** Folder dan file diberi ikon berwarna (simbol Unicode biasa yang jalan di font apa pun,
  atau ikon Nerd Font).
- **Template perintah.** Simpan perintah yang sering diketik dan jalankan dari daftar dengan satu tombol.
- **Panel GitHub.** Hubungkan akun, lalu unggah file dan folder yang Anda pilih, buat repositori, commit, push, pull,
  clone, dan lainnya tanpa mengetik perintah git.
- **Tema dan banner.** Lima tema bawaan, warna apa pun lewat kode hex, banner seni ASCII buatan sendiri, gaya border,
  dan pengaturan tata letak.
- **Tiga bahasa.** English (default), Bahasa Indonesia, dan 中文.
- **Layar utama Termux.** Satu perintah menjadikan OpenMux tampilan pertama setiap sesi Termux baru, dan `exit`
  menutup Termux.

## Kebutuhan

- Android dengan [Termux](https://termux.dev) (pasang dari F-Droid atau GitHub releases).
- **Go 1.23 atau lebih baru** untuk build (installer memasangnya otomatis lewat `pkg install golang`).
- **git** untuk fitur commit, push, pull, dan clone di GitHub (`pkg install git`). Mengunggah file yang dipilih memakai
  API web GitHub dan tidak butuh git.
- Koneksi internet untuk build pertama dan fitur GitHub.
- Opsional: aplikasi **Termux:API** dan `pkg install termux-api` untuk menyalin ke clipboard dan notifikasi "perintah
  selesai".

## Instalasi

```sh
pkg update
pkg install git
git clone https://github.com/USERNAME_ANDA/openmux.git
cd openmux
./install.sh
```

Installer akan membuild OpenMux, menyalinnya ke `$PREFIX/bin/openmux`, lalu bertanya apakah OpenMux dijadikan layar
utama Termux. Opsi yang berguna:

| Perintah | Fungsi |
| --- | --- |
| `./install.sh` | Build, pasang, lalu tanya soal layar utama Termux. |
| `./install.sh --default` | Sekaligus aktifkan layar utama Termux tanpa bertanya. |
| `./install.sh --no-default` | Hanya pasang. File startup shell Anda tidak diubah. |
| `./install.sh --yes` | Pasang paket yang kurang (Go, git) tanpa bertanya dulu. |

Jalankan dengan:

```sh
openmux
```

Cek versi dengan `openmux --version`.

## Jadikan OpenMux layar utama Termux

Aktifkan (installer bisa melakukannya untuk Anda):

```sh
openmux --autostart on
```

Buka sesi Termux **baru** (atau restart Termux) dan OpenMux menjadi yang pertama tampil.

Cara kerjanya: `openmux --autostart on` menambahkan blok kecil bertanda jelas ke `~/.bashrc` (dan `~/.zshrc` jika
ada). Cadangan file asli disimpan sekali sebagai `.bashrc.openmux-backup`.

- **`exit` menutup Termux.** Mengetik `exit` (atau `quit`) di OpenMux mengakhiri sesi. Anda *tidak* dibawa ke prompt
  Termux biasa. Jika itu sesi terakhir, aplikasi Termux tertutup.
- **Jika OpenMux crash**, Anda masuk ke shell biasa dengan pesan, jadi tidak akan terkunci.
- **Program lain tidak terpengaruh.** Hanya sesi interaktif yang punya terminal sungguhan yang memulai OpenMux. Skrip,
  Termux:Widget, Termux:Boot, Tasker, dan login SSH dilewati, dan shell yang dibuka *di dalam* OpenMux tidak pernah
  memulai OpenMux kedua.

Matikan kapan saja:

```sh
openmux --autostart off        # kembali ke layar Termux biasa
openmux --autostart status     # sedang aktif atau tidak?
```

**Jalan keluar darurat** (kalau ada masalah dan Anda ingin shell biasa sekarang juga):

| Cara | Efek |
| --- | --- |
| `OPENMUX_SKIP=1 bash` | Membuka satu shell biasa. |
| `touch ~/.config/openmux/no-autostart` | Menjeda auto-start. Hapus file itu untuk melanjutkan. |
| Tekan lama **NEW SESSION** di Termux → **Failsafe** | Sesi yang mengabaikan file startup Anda. |

## Mulai cepat

1. Ketik perintah lalu tekan **Enter**, misalnya `ls -la`.
2. Tekan **Tab** untuk melengkapi perintah dan path. Tekan **→** untuk menerima saran abu-abu.
3. Tekan **↑ / ↓** untuk memanggil perintah sebelumnya.
4. Ketik `help` untuk melihat semua tombol dan perintah.
5. Tekan **Ctrl+O** (atau ketik `settings`) untuk mengubah tampilan.
6. Ketik `github` (atau tekan **Ctrl+Alt+G**) untuk menghubungkan GitHub.

Tips untuk baris extra keys Termux: ketuk **CTRL**, lalu hurufnya. Untuk **Ctrl+Alt+Y** ketuk **CTRL**, **ALT**, lalu
**y**. Jika sebuah pintasan tidak bekerja di keyboard Anda, jalankan `keys` untuk melihat apa yang diterima OpenMux,
lalu pilih tombol sendiri di *Settings → Input & Keys*.

## Pintasan keyboard

| Tombol | Fungsi |
| --- | --- |
| `Enter` | Jalankan perintah (atau kirim jawaban ke perintah yang sedang bertanya). |
| `Tab` | Lengkapi perintah, riwayat, dan path file. |
| `→` di akhir baris | Terima saran abu-abu. |
| `↑` / `↓` | Riwayat perintah (atau gulir, lihat `Ctrl+T`). |
| `Ctrl+T` | Ganti `↑` / `↓` antara *riwayat* dan *gulir*. |
| `PgUp` / `PgDn` | Gulir output. |
| `Ctrl+P` / `Ctrl+N` | Perintah sebelumnya / berikutnya di riwayat. |
| `Ctrl+C` | Hentikan perintah yang berjalan. Jika tidak ada yang berjalan, hapus baris input. Tidak pernah menutup OpenMux. |
| `Esc` | Hapus input, atau kembali ke bagian bawah output. |
| `Ctrl+A` / `Ctrl+E` | Awal / akhir baris. |
| `Ctrl+W` / `Ctrl+K` | Hapus kata sebelumnya / hapus sampai akhir baris. |
| `Ctrl+U` | Hapus baris input. |
| `Ctrl+L` | Bersihkan output. |
| `Ctrl+O`, `Ctrl+G`, `F2`, `Alt+O`, `Alt+S` | Buka pengaturan. |
| `Ctrl+Alt+Y` (juga `Ctrl+Y`, `Alt+Y`) | Buka menu template perintah. |
| `Ctrl+Alt+G` (juga `Alt+G`) | Buka GitHub. |

Program yang butuh seluruh layar (`nano`, `vim`, `htop`, `less`, `man`, `ssh`, REPL seperti `python` tanpa argumen,
`git commit` tanpa `-m`) mengambil alih terminal sementara dan kembali ke OpenMux saat Anda keluar dari program itu.

## Perintah bawaan

| Perintah | Fungsi |
| --- | --- |
| `help` | Menampilkan tombol dan perintah. |
| `settings` | Membuka pengaturan. |
| `github` | Membuka panel GitHub. |
| `templates` (atau `tpl`) | Membuka menu template perintah. |
| `history` | Daftar perintah terakhir. Jalankan ulang dengan `!N`, ulangi yang terakhir dengan `!!`. |
| `fix` | Setelah salah ketik "command not found", menjalankan perintah yang sudah dibetulkan. |
| `copy` | Menyalin output terakhir ke clipboard (butuh Termux:API). |
| `clear` | Membersihkan output. |
| `keys` | Penguji tombol: menunjukkan persis apa yang dikirim sebuah tombol. Juga untuk memasang pintasan sendiri. |
| `cd` | Pindah direktori (`cd -` untuk kembali). |
| `exit` / `quit` | Menutup OpenMux (dan Termux, jika OpenMux jadi layar utama). |

Perintah lain dijalankan oleh shell Anda (`$SHELL -lc "…"`).

## Panduan pengaturan

Buka pengaturan dengan **Ctrl+O** atau `settings`. Pilih bagian dengan ↑/↓ dan **Enter**, ubah nilai dengan **←/→**
(atau Enter), kembali dengan **Esc**. Semua tersimpan otomatis dan langsung berlaku.

| Bagian | Yang bisa diubah |
| --- | --- |
| **Appearance** | Bahasa antarmuka, tema (midnight, graphite, forest, rose, daylight), dan warna apa pun lewat kode hex: latar, aksen, teks, sukses, peringatan, error. |
| **Banner** | Tampil/sembunyi, **editor banner** layar penuh dengan pratinjau langsung (tempel seni ASCII, atau awali teks dengan `@/path/ke/file.txt` untuk memuat file), preset, perataan, warna. |
| **Layout** | Gaya ikon file (`symbols`, `nerd`, `off`), gaya header, jam, bilah status, petunjuk tombol, bar samping output, waktu dan durasi, baris kode keluar, pembungkusan baris. |
| **Input & Keys** | Mode `↑`/`↓`, simbol prompt, teks placeholder, saran, gaya dan warna border, pintasan sendiri untuk pengaturan, template, dan GitHub, opsi "ketuk lencana GitHub", tinggi input. |
| **Output & Shell** | Output `stack` atau `replace` (replace membersihkan layar sebelum setiap perintah), jumlah hasil dan baris yang disimpan, login shell, timeout perintah, "notifikasi saat selesai", simpan riwayat, direktori awal. |
| **About & Reset** | Versi, lokasi file, reset semua ke default (tekan Enter dua kali). |

Warna berupa kode hex biasa seperti `#8fa8ff`. Abu-abu yang lebih lembut dan garis pemisah diturunkan otomatis dari
warna teks dan latar, jadi dua atau tiga warna sudah cukup untuk tema yang bagus. Ketik `default` pada latar untuk
memakai latar terminal Anda sendiri.

## Panduan GitHub untuk pemula

Buka panel dengan `github` atau **Ctrl+Alt+G**. Logo **GitHub** di pojok kanan atas header menampilkan titik hijau
saat Anda terhubung. (Opsional: aktifkan *Settings → Input & Keys → Tap the GitHub badge* agar panel bisa dibuka dengan
mengetuk logo. Selama opsi itu aktif, Termux mengirim ketukan ke OpenMux sehingga mengetuk tidak lagi membuka
keyboard.)

### Hubungkan akun (sekali saja)

1. Di panel GitHub pilih **Connect GitHub → Open the token page in the browser**. Ini membuka halaman "new personal
   access token" GitHub dengan izin yang benar (`repo`) sudah terpilih.
2. Buat token lalu **salin**. (GitHub hanya menampilkannya sekali.)
3. Kembali ke OpenMux, pilih **Connect with a token**, tekan lama pada input, **Paste**, tekan Enter.

Panel kini menampilkan akun Anda, nama dan email git, kondisi folder saat ini (branch, jumlah perubahan, repositori
yang terhubung), dan daftar repositori Anda.

### Unggah file atau folder

1. Pilih **Upload files or folders**.
2. Bergerak dengan `↑/↓`. Tekan **Enter** untuk mencentang file atau folder, **→** untuk membuka folder, **←** untuk
   kembali. Centang sebanyak yang Anda mau. `a` mencentang semua di folder itu, `c` menghapus centang, `h`
   menampilkan file tersembunyi.
3. Tekan **`u`** (atau baris hijau **Upload selected** di paling atas) untuk melanjutkan.
4. Pilih tujuannya: **repositori baru** (beri nama, deskripsi, privat atau publik) atau salah satu repositori yang sudah
   ada.
5. Tulis deskripsi singkat unggahan ini, tinjau ringkasannya, lalu pilih **Upload now**.

File besar (di atas 50 MB), tautan, dan folder seperti `node_modules` dilewati, dan layar hasil menyebutkan jumlahnya.

### Aksi sehari-hari

| Aksi | Fungsi |
| --- | --- |
| **Commit and push this folder** | Menyimpan semua perubahan di folder saat ini dan mengirimnya ke GitHub. |
| **Pull latest changes** | Mengunduh perubahan yang dibuat di tempat lain. |
| **Clone** repositori | Mengunduh salah satu repositori Anda ke folder saat ini. |
| **New repository** | Membuat repositori kosong di GitHub. |
| **Make private / public** | Mengubah siapa yang bisa melihat repositori. |
| **Delete repository** | Menghapus permanen. Anda harus mengetik nama repositori untuk konfirmasi. |
| **Set my git name and email** | Identitas yang menempel pada perubahan Anda. |
| **Disconnect GitHub** | Menghapus token dari perangkat ini. |

OpenMux mencakup tugas yang umum. Untuk hal lain (branch, issue, pull request…) Anda tetap bisa memakai `git` atau
`gh` langsung di dalam OpenMux.

## Template perintah

Buka menu dengan **Ctrl+Alt+Y** (atau `templates`). Awalnya kosong.

- **Baru:** pilih **+ New template** (atau tekan `n`), ketik nama, Enter, ketik perintah, Enter.
- **Jalankan:** pilih template lalu tekan **Enter**.
- **Sisipkan tanpa menjalankan:** tekan **→** agar perintah masuk ke kolom input dan bisa diedit dulu.
- **Edit / hapus:** tekan `e` untuk edit, `d` dua kali untuk hapus.

Maksimal 50 template disimpan di `~/.config/openmux/templates.json`.

## Lokasi penyimpanan

| File | Isi |
| --- | --- |
| `~/.config/openmux/config.json` | Pengaturan Anda. Aman diedit manual. |
| `~/.config/openmux/templates.json` | Template perintah Anda. |
| `~/.config/openmux/history` | Riwayat perintah (bisa dimatikan di pengaturan). |
| `~/.config/openmux/github.json` | Token GitHub dan nama akun Anda (mode file `0600`). |
| `~/.config/openmux/no-autostart` | Jika file ini ada, auto-start dijeda. |
| `~/.bashrc` (dan `~/.zshrc`) | Berisi blok auto-start selama fitur itu aktif. |

## Keterbatasan

- **Bukan shell yang persisten.** Setiap perintah berjalan di shell baru (`$SHELL -lc`), hanya `cd` yang diingat.
  Variabel dari `export`, fungsi shell, dan alias dari `~/.bashrc` tidak terbawa dari satu perintah ke perintah
  berikutnya. Gabungkan beberapa langkah dalam satu baris (`cd app && npm install`) atau pakai skrip atau template.
- Program layar penuh meninggalkan OpenMux sementara (lihat di atas).
- Dibuat untuk Termux di Android. Memakai system call Linux dan tidak bisa dibuild di Windows.
- Beberapa keyboard tidak bisa mengirim kombinasi tertentu (misalnya `Ctrl+0`). Pakai perintah `keys` untuk mencari
  kombinasi yang berfungsi lalu pasang di pengaturan.
- Ikon file tidak memakai emoji. Jika sebuah simbol tampil sebagai kotak kosong di font Anda, ubah *File icons* ke
  `nerd` (dengan Nerd Font) atau `off`.

## Pemecahan masalah

**Saya ingin layar Termux biasa sekarang.** Jalankan `OPENMUX_SKIP=1 bash`, atau pakai sesi *Failsafe*. Untuk
permanen jalankan `openmux --autostart off`.

**OpenMux bilang "needs an interactive terminal".** OpenMux harus dijalankan manual di sesi Termux, bukan dari pipe
atau skrip.

**`./install.sh` bilang Go tidak ada.** Jalankan `pkg install golang`, lalu jalankan installer lagi.

**Build gagal atau tidak mengunduh apa pun.** Build pertama butuh internet untuk mengambil modul Go. Periksa koneksi
lalu jalankan `./install.sh` lagi.

**Sebuah pintasan tidak bereaksi.** Jalankan `keys`, tekan kombinasinya, dan lihat apa yang tampil. Lalu pasang tombol
sendiri di *Settings → Input & Keys*.

**GitHub bilang token ditolak.** Pastikan token disalin utuh dan punya izin `repo`. Pilih **Disconnect GitHub**, lalu
hubungkan lagi.

**`commit`, `push`, `pull`, atau `clone` gagal dengan "git is not installed".** Jalankan `pkg install git`.

**Warna terlihat aneh.** Pakai *Settings → Appearance → Theme* untuk mulai dari tema bawaan, atau *About & Reset →
Reset all settings*.

## Uninstall

```sh
./uninstall.sh            # hapus OpenMux dan matikan auto-start, pengaturan tetap disimpan
./uninstall.sh --purge    # sekaligus hapus pengaturan, template, riwayat, dan token GitHub
```

Setelah itu buka sesi Termux baru untuk melihat layar biasa.

## Build dari source

```sh
git clone https://github.com/USERNAME_ANDA/openmux.git
cd openmux
go mod tidy
go build -trimpath -ldflags "-s -w" -o openmux ./cmd/openmux
./openmux --version
```

Kode ada di `cmd/openmux/`: `main.go` (antarmuka dan shell), `github.go` (panel GitHub), `templates.go` (template dan
ikon file), `cli.go` (opsi baris perintah dan auto-start), `i18n*.go` (terjemahan).

## Keamanan dan privasi

- OpenMux tidak mengumpulkan atau mengirim data apa pun. Satu-satunya lalu lintas jaringan adalah yang *Anda* minta:
  API GitHub dan `git` ke `github.com`.
- Token GitHub Anda disimpan di perangkat pada `~/.config/openmux/github.json`, hanya terbaca oleh user Termux Anda.
  Token tidak dienkripsi. Pakai token dengan izin `repo` saja, dan putuskan koneksi saat tidak dibutuhkan lagi.
- Jangan pernah meng-commit `~/.config/openmux/` ke repositori.

## Lisensi

MIT. Lihat [LICENSE](LICENSE).
