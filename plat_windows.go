package main

import (
	"errors"
	"fmt"
	"image"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func hideWindow(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000 | 0x00004000} // sans fenêtre, priorité réduite
}

func fileExtra(st fs.FileInfo) (time.Time, bool) {
	d, ok := st.Sys().(*syscall.Win32FileAttributeData)
	if !ok {
		return time.Time{}, false
	}
	const cloud = 0x1000 | 0x40000 | 0x400000 // hors ligne, rappel à l'ouverture / à la lecture
	return time.Unix(0, d.CreationTime.Nanoseconds()), d.FileAttributes&cloud != 0
}

func fileOwner(p string) string {
	sd, err := windows.GetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return ""
	}
	sid, _, err := sd.Owner()
	if err != nil || sid == nil {
		return ""
	}
	a, d, _, err := sid.LookupAccount("")
	if err != nil {
		return ""
	}
	return d + "\\" + a
}

func u16(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }

func openFile(p string, reveal bool) error {
	if reveal {
		c := exec.Command("explorer.exe")
		c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + p + `"`}
		return c.Start()
	}
	return windows.ShellExecute(0, u16("open"), u16(p), nil, nil, windows.SW_SHOWNORMAL)
}

func alert(s string) { windows.MessageBox(0, u16(s), u16("CarbonPix"), 0x40) }

func appPath(exe string) string {
	for _, r := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
		k, e := registry.OpenKey(r, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\`+exe, registry.QUERY_VALUE)
		if e != nil {
			continue
		}
		v, _, e := k.GetStringValue("")
		k.Close()
		v = strings.Trim(v, `"`)
		if _, se := os.Stat(v); e == nil && se == nil {
			return v
		}
	}
	return ""
}

func openWindow(url string) error {
	if bundledWindow(url) == nil {
		return nil
	}
	return systemWindow(url)
}

func systemWindow(url string) error {
	for _, exe := range []string{appPath("msedge.exe"), filepath.Join(os.Getenv("ProgramFiles(x86)"), `Microsoft\Edge\Application\msedge.exe`), appPath("chrome.exe")} {
		if exe == "" {
			continue
		}
		if _, e := os.Stat(exe); e != nil {
			continue
		}
		c := exec.Command(exe, "--app="+url, "--user-data-dir="+filepath.Join(dataDir, "fenetre"), "--no-first-run", "--no-default-browser-check", "--disable-sync",
			"--disable-background-networking", "--disable-component-update", "--disable-extensions", "--disk-cache-size=1",
			// Aucun accès réseau pour cette fenêtre, sauf vers l'application elle-même.
			"--host-resolver-rules=MAP * ~NOTFOUND , EXCLUDE 127.0.0.1", "--proxy-server=http://127.0.0.1:9", "--window-size=1400,900")
		if c.Start() == nil {
			return nil
		}
	}
	return windows.ShellExecute(0, u16("open"), u16(url), nil, nil, windows.SW_SHOWNORMAL)
}

func appData() string {
	b := os.Getenv("LOCALAPPDATA")
	if b == "" {
		b = os.TempDir()
	}
	return filepath.Join(b, "CarbonPix")
}

func systemVolume(p string) bool {
	v := filepath.VolumeName(p)
	return strings.EqualFold(v, os.Getenv("SystemDrive")) || strings.HasPrefix(v, `\\`)
}

func known(id *windows.KNOWNFOLDERID) string { p, _ := windows.KnownFolderPath(id, 0); return p }

func desktopDir() string { return known(windows.FOLDERID_Desktop) }

func picturesDir() string {
	if p := known(windows.FOLDERID_Pictures); p != "" {
		return p
	}
	h, _ := os.UserHomeDir()
	return h
}

// volumes : toutes les lettres possibles, pour retrouver un disque qui en a changé.
func volumes() (out []string) {
	for c := 'C'; c <= 'Z'; c++ {
		out = append(out, string(c)+":")
	}
	return
}

func roots() []place {
	var out []place
	mask, _ := windows.GetLogicalDrives()
	for i := 0; i < 26; i++ {
		if mask&(1<<i) == 0 {
			continue
		}
		d := string(rune('A'+i)) + `:\`
		var name [260]uint16
		if windows.GetVolumeInformation(u16(d), &name[0], 260, nil, nil, nil, nil, 0) != nil {
			if t := windows.GetDriveType(u16(d)); t == windows.DRIVE_FIXED || t == windows.DRIVE_REMOVABLE {
				out = append(out, place{"Disque verrouillé (" + d[:2] + ")", d})
			}
			continue
		}
		n := windows.UTF16ToString(name[:])
		if n == "" {
			n = "Disque"
			if windows.GetDriveType(u16(d)) == windows.DRIVE_REMOVABLE {
				n = "Disque amovible"
			}
		}
		out = append(out, place{n + " (" + d[:2] + ")", d})
	}
	for _, k := range []struct {
		n  string
		id *windows.KNOWNFOLDERID
	}{{"Images", windows.FOLDERID_Pictures}, {"Vidéos", windows.FOLDERID_Videos}, {"Documents", windows.FOLDERID_Documents}, {"Téléchargements", windows.FOLDERID_Downloads}, {"Bureau", windows.FOLDERID_Desktop}} {
		if p := known(k.id); p != "" {
			out = append(out, place{k.n, p})
		}
	}
	return out
}

// ---------- COM ----------

var (
	ole32    = windows.NewLazySystemDLL("ole32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	user32   = windows.NewLazySystemDLL("user32.dll")
	coCreate = ole32.NewProc("CoCreateInstance")
	shItem   = shell32.NewProc("SHCreateItemFromParsingName")
	shFileOp = shell32.NewProc("SHFileOperationW")

	clsLink  = windows.GUID{Data1: 0x00021401, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidLink  = windows.GUID{Data1: 0x000214F9, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidPFile = windows.GUID{Data1: 0x0000010B, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidThumb = windows.GUID{Data1: 0xbcc18b79, Data2: 0xba16, Data3: 0x442f, Data4: [8]byte{0x80, 0xc4, 0x8a, 0x59, 0xc3, 0x0c, 0x46, 0x3b}}
)

type comObj struct{ vt *[32]uintptr }

func (o *comObj) call(i int, a ...uintptr) error {
	r, _, _ := syscall.SyscallN(o.vt[i], append([]uintptr{uintptr(unsafe.Pointer(o))}, a...)...)
	if int32(r) < 0 {
		return fmt.Errorf("erreur Windows 0x%08X", uint32(r))
	}
	return nil
}

type linker struct {
	sl, pf *comObj
	icon   string // image du raccourci, sinon celle de la cible
}

func newLinker() (*linker, error) {
	runtime.LockOSThread()
	windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
	l := &linker{}
	r, _, _ := coCreate.Call(uintptr(unsafe.Pointer(&clsLink)), 0, 1, uintptr(unsafe.Pointer(&iidLink)), uintptr(unsafe.Pointer(&l.sl)))
	if int32(r) < 0 {
		return nil, fmt.Errorf("raccourcis indisponibles (0x%08X)", uint32(r))
	}
	if e := l.sl.call(0, uintptr(unsafe.Pointer(&iidPFile)), uintptr(unsafe.Pointer(&l.pf))); e != nil {
		return nil, e
	}
	return l, nil
}

func (l *linker) close() {
	l.pf.call(2)
	l.sl.call(2)
	windows.CoUninitialize()
	runtime.UnlockOSThread()
}

// makeApp crée un raccourci qui demande quelque chose à CarbonPix (jouer un extrait, une compilation).
func (l *linker) makeApp(link string, args []string, desc string, t time.Time) error {
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	var q []string
	for _, a := range args {
		q = append(q, syscall.EscapeArg(a))
	}
	return l.write(link, exe, strings.Join(q, " "), desc, t)
}

func (l *linker) make(link, target, desc string, t time.Time) error {
	return l.write(link, target, "", desc, t)
}

func (l *linker) write(link, target, args, desc string, t time.Time) error {
	s := func(i int, v string, x ...uintptr) error {
		p, err := windows.UTF16PtrFromString(v)
		if err != nil {
			return err
		}
		e := l.sl.call(i, append([]uintptr{uintptr(unsafe.Pointer(p))}, x...)...)
		runtime.KeepAlive(p)
		return e
	}
	if e := s(20, target); e != nil {
		return e
	}
	s(9, filepath.Dir(target))
	s(7, desc)
	s(11, args)
	if l.icon != "" {
		s(17, l.icon, 0)
	}
	p := u16(link)
	if e := l.pf.call(6, uintptr(unsafe.Pointer(p)), 1); e != nil {
		return e
	}
	runtime.KeepAlive(p)
	// Le raccourci porte la vraie date : trier par date fonctionne aussi dans l'Explorateur.
	if t.Year() > 1601 {
		if h, e := windows.CreateFile(p, windows.FILE_WRITE_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0); e == nil {
			ft := filetime(t)
			windows.SetFileTime(h, &ft, nil, &ft)
			windows.CloseHandle(h)
		}
	}
	return nil
}

func filetime(t time.Time) windows.Filetime {
	v := uint64(t.Unix()+11644473600)*10000000 + uint64(t.Nanosecond()/100)
	return windows.Filetime{LowDateTime: uint32(v), HighDateTime: uint32(v >> 32)}
}

// recycle envoie un fichier à la Corbeille.
func recycle(p string) error {
	from, e := windows.UTF16FromString(p)
	if e != nil {
		return e
	}
	from = append(from, 0)
	op := struct {
		hwnd    uintptr
		fn      uint32
		from    *uint16
		to      *uint16
		flags   uint16
		aborted int32
		maps    uintptr
		title   *uint16
	}{fn: 3, from: &from[0], flags: 0x40 | 0x10 | 0x4 | 0x400 | 0x4000}
	r, _, _ := shFileOp.Call(uintptr(unsafe.Pointer(&op)))
	runtime.KeepAlive(from)
	if r != 0 || op.aborted != 0 {
		return fmt.Errorf("Corbeille indisponible pour ce fichier (code %d)", r)
	}
	if _, e := os.Stat(p); e == nil {
		return errors.New("le fichier est toujours présent")
	}
	return nil
}

// shellThumb demande à Windows sa propre miniature (vidéos, HEIC, RAW).
// Appelée seulement dans un processus auxiliaire, car les codecs tiers peuvent planter.
func shellThumb(p string, sz int) (image.Image, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
	defer windows.CoUninitialize()
	var o *comObj
	r, _, _ := shItem.Call(uintptr(unsafe.Pointer(u16(p))), 0, uintptr(unsafe.Pointer(&iidThumb)), uintptr(unsafe.Pointer(&o)))
	if int32(r) < 0 || o == nil {
		return nil, errors.New("pas de miniature")
	}
	defer o.call(2)
	var hb uintptr
	if e := o.call(3, uintptr(sz)|uintptr(sz)<<32, 0x8|0x1, uintptr(unsafe.Pointer(&hb))); e != nil || hb == 0 {
		return nil, errors.New("pas de miniature")
	}
	defer gdi32.NewProc("DeleteObject").Call(hb)
	var bm struct {
		typ, w, h, wb int32
		planes, bpp   uint16
		bits          uintptr
	}
	gdi32.NewProc("GetObjectW").Call(hb, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm)))
	if bm.w <= 0 || bm.h <= 0 || bm.w > 4096 || bm.h > 4096 {
		return nil, errors.New("miniature invalide")
	}
	hdr := struct {
		size          uint32
		w, h          int32
		planes, bpp   uint16
		comp, imgSize uint32
		x, y          int32
		used, imp     uint32
		pad           [4]uint32
	}{size: 40, w: bm.w, h: -bm.h, planes: 1, bpp: 32}
	im := image.NewRGBA(image.Rect(0, 0, int(bm.w), int(bm.h)))
	dc, _, _ := user32.NewProc("GetDC").Call(0)
	defer user32.NewProc("ReleaseDC").Call(0, dc)
	n, _, _ := gdi32.NewProc("GetDIBits").Call(dc, hb, 0, uintptr(bm.h), uintptr(unsafe.Pointer(&im.Pix[0])), uintptr(unsafe.Pointer(&hdr)), 0)
	if n == 0 {
		return nil, errors.New("miniature illisible")
	}
	for i := 0; i < len(im.Pix); i += 4 {
		im.Pix[i], im.Pix[i+2], im.Pix[i+3] = im.Pix[i+2], im.Pix[i], 255
	}
	return im, nil
}

// watchDir prévient dès qu'un fichier est ajouté, modifié, renommé ou supprimé sous ce dossier.
func watchDir(root string, quit chan struct{}, poke func()) {
	h, e := windows.CreateFile(u16(root), windows.FILE_LIST_DIRECTORY, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OVERLAPPED, 0)
	if e != nil {
		return
	}
	defer windows.CloseHandle(h)
	ev, e := windows.CreateEvent(nil, 1, 0, nil)
	if e != nil {
		return
	}
	defer windows.CloseHandle(ev)
	buf := make([]byte, 64<<10)
	const mask = windows.FILE_NOTIFY_CHANGE_FILE_NAME | windows.FILE_NOTIFY_CHANGE_DIR_NAME | windows.FILE_NOTIFY_CHANGE_LAST_WRITE | windows.FILE_NOTIFY_CHANGE_SIZE
	for {
		windows.ResetEvent(ev)
		ov := &windows.Overlapped{HEvent: ev}
		var n uint32
		if e = windows.ReadDirectoryChanges(h, &buf[0], uint32(len(buf)), true, mask, nil, ov, 0); e != nil && e != windows.ERROR_IO_PENDING {
			return // disque retiré
		}
		for {
			select {
			case <-quit:
				windows.CancelIoEx(h, ov)
				windows.GetOverlappedResult(h, ov, &n, true)
				return
			default:
			}
			if r, _ := windows.WaitForSingleObject(ev, 500); r == windows.WAIT_OBJECT_0 {
				break
			}
		}
		if e = windows.GetOverlappedResult(h, ov, &n, false); e != nil && e != windows.ERROR_NOTIFY_ENUM_DIR {
			return
		}
		if n == 0 { // trop de changements à la fois pour les nommer
			poke()
			continue
		}
		for i := uint32(0); i+12 <= n; {
			x := (*windows.FileNotifyInformation)(unsafe.Pointer(&buf[i]))
			nm := windows.UTF16ToString(unsafe.Slice(&x.FileName, x.FileNameLength/2))
			if relevant(root, filepath.Join(root, nm)) {
				poke()
			}
			if x.NextEntryOffset == 0 {
				break
			}
			i += x.NextEntryOffset
		}
	}
}
