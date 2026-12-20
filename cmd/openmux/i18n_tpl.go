package main

var idExtra = map[string]string{
	"Templates": "Template", "Esc close": "Esc tutup", "New template": "Template baru", "Edit template": "Edit template",
	"Name": "Nama", "Command": "Perintah",
	"No templates yet. Create your first one to run commands with a single tap.": "Belum ada template. Buat yang pertama agar perintah bisa dijalankan sekali pilih.",
	"↑↓ select · Enter run · → insert · n new · e edit · d delete": "↑↓ pilih · Enter jalankan · → sisipkan · n baru · e edit · d hapus",
	"Enter run · n new · Esc close": "Enter jalankan · n baru · Esc tutup",
	"Enter next · Esc cancel": "Enter lanjut · Esc batal",
	"Name is required": "Nama wajib diisi", "Command is required": "Perintah wajib diisi",
	"Template saved": "Template tersimpan", "Template deleted": "Template dihapus",
	"Press d again to delete": "Tekan d lagi untuk menghapus",
	"Wait for the running command to finish": "Tunggu perintah yang berjalan selesai",
	"Too many templates (max 50)": "Terlalu banyak template (maks 50)",
	"Template shortcut": "Pintasan template",
	"Choose your own key combination for opening the template menu. Built in: Ctrl+Alt+Y, Ctrl+Y, Alt+Y. Run the keys command to test what your keyboard sends.": "Pilih kombinasi tombol sendiri untuk membuka menu template. Bawaan: Ctrl+Alt+Y, Ctrl+Y, Alt+Y. Jalankan perintah keys untuk menguji tombol yang dikirim keyboard.",
	"File icons": "Ikon berkas",
	"Show icons next to files and folders in ls output. emoji uses emoji, simple uses plain symbols.": "Tampilkan ikon di samping berkas dan folder pada output ls. emoji memakai emoji, simple memakai simbol biasa.",
	"simple": "sederhana", "emoji": "emoji",
	"Press the key combination you want to use for the template menu.": "Tekan kombinasi tombol yang ingin dipakai untuk menu template.",
	"Use this key to open the template menu?": "Pakai tombol ini untuk membuka menu template?",
	"saved commands you can run from a list (Ctrl+Alt+Y)": "perintah tersimpan yang bisa dijalankan dari daftar (Ctrl+Alt+Y)",
	"open the template menu": "buka menu template",
	"saved commands (Ctrl+Alt+Y)": "perintah tersimpan (Ctrl+Alt+Y)",
}

var zhExtra = map[string]string{
	"Templates": "命令模板", "Esc close": "Esc 关闭", "New template": "新建模板", "Edit template": "编辑模板",
	"Name": "名称", "Command": "命令",
	"No templates yet. Create your first one to run commands with a single tap.": "还没有模板。创建第一个模板，即可一键运行命令。",
	"↑↓ select · Enter run · → insert · n new · e edit · d delete": "↑↓ 选择 · 回车运行 · → 插入 · n 新建 · e 编辑 · d 删除",
	"Enter run · n new · Esc close": "回车运行 · n 新建 · Esc 关闭",
	"Enter next · Esc cancel": "回车继续 · Esc 取消",
	"Name is required": "请输入名称", "Command is required": "请输入命令",
	"Template saved": "模板已保存", "Template deleted": "模板已删除",
	"Press d again to delete": "再按一次 d 删除",
	"Wait for the running command to finish": "请等待当前命令结束",
	"Too many templates (max 50)": "模板过多（最多 50 个）",
	"Template shortcut": "模板快捷键",
	"Choose your own key combination for opening the template menu. Built in: Ctrl+Alt+Y, Ctrl+Y, Alt+Y. Run the keys command to test what your keyboard sends.": "自定义打开模板菜单的按键组合。内置：Ctrl+Alt+Y、Ctrl+Y、Alt+Y。运行 keys 命令可测试键盘发送的按键。",
	"File icons": "文件图标",
	"Show icons next to files and folders in ls output. emoji uses emoji, simple uses plain symbols.": "在 ls 输出中为文件和文件夹显示图标。emoji 使用表情符号，simple 使用普通符号。",
	"simple": "简洁", "emoji": "表情",
	"Press the key combination you want to use for the template menu.": "请按下想用来打开模板菜单的按键组合。",
	"Use this key to open the template menu?": "使用此按键打开模板菜单？",
	"saved commands you can run from a list (Ctrl+Alt+Y)": "可从列表运行的已保存命令（Ctrl+Alt+Y）",
	"open the template menu": "打开命令模板菜单",
	"saved commands (Ctrl+Alt+Y)": "已保存命令 (Ctrl+Alt+Y)",
}

func init() {
	for k, v := range idExtra {
		idText[k] = v
	}
	for k, v := range zhExtra {
		zhText[k] = v
	}
}
