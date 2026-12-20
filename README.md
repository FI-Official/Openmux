# OpenMux v0.2.0

Ruang kerja perintah yang tenang dan mobile-first untuk Termux. Rilis ini mendesain ulang tampilan,
menambah output live, dan memperbaiki beberapa bug.

## Baru
- **Output live + bisa dihentikan**: output tampil saat command berjalan, `Ctrl+C` menghentikan command
  (bukan menutup aplikasi). Timer berjalan terlihat di status.
- **Feed sesi**: semua command sesi ini tersusun sebagai kartu, bisa di-scroll (sebelumnya hanya 1 command terakhir).
- **Info git di header**: branch, jumlah file berubah (`±3`), ahead/behind (`↑1 ↓2`).
- **Ghost suggestion** gaya fish dari riwayat/PATH, **Tab melengkapi path** file & folder.
- **`fix`**: salah ketik command? OpenMux menyarankan yang benar, ketik `fix` untuk menjalankannya.
- **`copy`**: salin output terakhir ke clipboard (butuh `termux-api`).
- **`history`, `!!`, `!N`** untuk mengulang command.
- Layout otomatis ringkas saat keyboard Android terbuka (tinggi < 18 baris).
- Palet warna baru: satu aksen periwinkle lembut, tiga level teks, tiga warna semantik.

## Fitur: ikon file & template command
- **Ikon file/folder**: `ls`, `ls -l`, `ls -la`, `ls dir`, `ls -R` otomatis diberi ikon (📁 folder, 🐍 .py, 📝 dokumen,
  📦 arsip, 🎨 gambar, dll.). Folder berwarna aksen. Pilihan di Settings > Layout > File icons: emoji, simple, off.
- **Template command**: tekan `Ctrl+Alt+Y` (atau `Ctrl+Y` / `Alt+Y`, atau ketik `templates`) untuk membuka daftar template.
  Awalnya kosong. Pilih "+ New template" (atau tekan `n`), isi nama dan command. Di daftar: Enter = jalankan,
  → = sisipkan ke input tanpa menjalankan, `e` = edit, `d` dua kali = hapus. Disimpan di `~/.config/openmux/templates.json`
  (maks 50). Tombol pembuka bisa diganti di Settings > Input & Keys > Template shortcut.

## Fitur: GitHub (ketik `github` atau `Ctrl+Alt+G`)
Logo/badge **GitHub** ada di pojok kanan atas header (titik hijau = sudah terhubung). Tekan `Ctrl+Alt+G` (atau `Alt+G`),
ketik `github`, atau ketuk badge-nya (aktifkan dulu Settings > Input & Keys > "Tap the GitHub badge", lalu restart).
- **Hubungkan**: pilih "Open the token page", buat token (izin `repo`), salin, lalu "Connect with a token" dan tempel.
  Token disimpan di `~/.config/openmux/github.json` (izin 0600) dan hanya dipakai untuk GitHub.
- **Panel info**: akun, identitas git (nama/email), status folder ini (branch, perubahan, ahead/behind, repo terhubung),
  dan daftar repositori Anda.
- **Upload file/folder**: pilih banyak sekaligus (Enter/Spasi mencentang, → buka folder, ← kembali, `a` semua, `c` kosongkan,
  `h` file tersembunyi, **`u` = lanjut upload**, atau pilih tombol hijau "Upload selected" di baris paling atas), pilih repositori tujuan atau buat baru, tulis deskripsi, lalu unggah sebagai satu commit.
  Tidak perlu git terpasang untuk upload.
- **Repositori baru** (private/public, README opsional), **commit & push** folder ini, **pull**, clone,
  ubah visibilitas, hapus repositori (dengan konfirmasi mengetik nama), atur nama & email git.
- Shortcut bisa diganti di Settings > Input & Keys > GitHub shortcut.

## Ikon file/folder
`ls` memakai ikon non-emoji. Settings > Layout > File icons: `symbols` (simbol Unicode berwarna, jalan di font apa pun),
`nerd` (butuh Nerd Font), atau `off`.

## Pengaturan (Ctrl+O, Ctrl+G, F2, atau ketik `settings`)
Disimpan otomatis di `~/.config/openmux/config.json` dan berlaku langsung. Menu dua tingkat:
pilih bagian, lalu ubah isinya (Up/Down pilih, Left/Right ganti nilai, Enter edit, Esc kembali).

- **Appearance**: bahasa antarmuka (English default, Bahasa Indonesia, 中文), theme (midnight, graphite, forest, rose, daylight) dan warna hex bebas: Background, Accent, Text, Success, Warning, Error.
- **Banner**: tampil/sembunyi, editor layar penuh multi-baris dengan preview langsung, preset (block, box, slim, mini), rata kiri/tengah, warna banner. Mendukung `@/path/file.txt`.
- **Layout**: gaya header (full/compact/none), jam, status bar, hint tombol, bar samping output, waktu & durasi, baris exit code, bungkus baris panjang.
- **Input & Keys**: mode Up/Down (history/scroll), simbol prompt, placeholder, saran (all/history/off), gaya & warna border, tinggi maksimal input.
- **Output & Shell**: stack/replace, jumlah hasil yang disimpan, batas baris, login shell, timeout command, notifikasi Termux saat command lama selesai, simpan riwayat, folder awal.
- **About & Reset**: versi, lokasi file, reset ke default.

## Tombol penting
- `Ctrl+T`: ganti Up/Down antara history dan scroll.
- `Ctrl+C`: seperti shell Termux. Menghentikan command yang berjalan, atau membatalkan teks yang sedang diketik.
  Tidak pernah menutup OpenMux. Keluar hanya lewat command `exit`.
- Buka pengaturan: `0` pada prompt kosong (Termux mengirim Ctrl+0 sebagai angka 0 biasa), `Ctrl+O`, `Ctrl+G`, `F2`,
  `Alt+O`, `Alt+0`, `Alt+S`, atau ketik `settings`. Opsi "Zero key = Ctrl+0" bisa dimatikan di Settings > Input & Keys.
  Jalankan `keys` untuk melihat tombol apa yang diterima OpenMux dan pasang tombol sendiri di Settings shortcut.
- Command yang meminta jawaban (`pkg upgrade`, `pkg install`, `apt ...`) berjalan DI DALAM OpenMux:
  ketik jawaban (mis. `y`) di kolom input lalu Enter. Hanya program layar penuh (nano, vim, htop, less, man, ssh,
  REPL, git commit tanpa -m) yang membuka terminal biasa.

## Bug yang diperbaiki
- Output berwarna ANSI merusak wrapping/tampilan → kini dibersihkan (ANSI, `\r` progress bar, tab).
- Animasi "reveal" per baris 22 ms membuat output besar butuh menit → dihapus, diganti streaming.
- Teks yang sedang diketik hilang jika menekan Enter saat command masih berjalan.
- `Ctrl+C` di dalam program interaktif (mis. `pkg upgrade`) menutup OpenMux → kini SIGINT hanya mengenai program tersebut.
- Baris output panjang (>64 KB) dan memori tak terbatas → dibatasi, baris lama dipangkas.
- stderr non-error (mis. progress git) tidak lagi diwarnai merah semua.
- `git` meminta kredensial lewat /dev/tty dan membuat UI bentrok → `GIT_TERMINAL_PROMPT=0`, pager dimatikan.
- `pkg/apt install` tanpa `-y`, `git commit` tanpa `-m`, REPL (`python`, `node`, dll.) kini dijalankan interaktif otomatis.
- Saran command muncul meski command sudah valid (mis. ketik `ls` disarankan `lsof`).
- Hint "Did you mean" salah kata pada pipeline → kata diambil dari pesan error shell.
- Riwayat berurutan duplikat tidak lagi ditulis ulang.
- Hitung jarak edit di tiap render dihilangkan (di-cache), layout tidak lagi bergeser saat saran muncul/hilang.

## Tombol
- Enter: jalankan · Tab: lengkapi · Right: terima saran
- Up/Down, PgUp/PgDn: scroll output
- Ctrl+P / Ctrl+N: riwayat · Ctrl+C: stop / batal
- Ctrl+A/E: awal/akhir · Ctrl+W: hapus kata · Ctrl+K: hapus ke akhir · Ctrl+U: hapus input · Ctrl+L: bersihkan feed

## Build di Termux
```sh
pkg update
pkg install golang
cd ~/OpenMux-v0.2.0-source
go mod tidy
go build -o openmux ./cmd/openmux
install -Dm700 ./openmux "$PREFIX/bin/openmux"
openmux
```

## Perilaku sentuhan Android
OpenMux tidak meminta mouse event, jadi Termux tetap menangani tap (memunculkan keyboard) dan pinch (ukuran font).
Catatan: kode memakai syscall Linux/Android (tidak untuk Windows).
