package main

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/klauspost/compress/zstd"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var payload []byte // rempli seulement dans l'installateur
const uninstKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\ChronoClasseur`

func english0() bool {
	l, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage").Call()
	return l&0x3ff != 0x0c // autre que le français
}

func pickLang(fr, en string) string {
	if english0() {
		return en
	}
	return fr
}

func installDir() string {
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "ChronoClasseur")
}

func shortcuts() []string {
	return []string{filepath.Join(known(windows.FOLDERID_Desktop), "ChronoClasseur.lnk"), filepath.Join(known(windows.FOLDERID_Programs), "ChronoClasseur.lnk")}
}

func ask(s string, defaultNo bool) bool {
	flags := uint32(0x21)
	if defaultNo {
		flags |= 0x100 // « Annuler » choisi par défaut
	}
	r, _ := windows.MessageBox(0, u16(s), u16("ChronoClasseur"), flags)
	return r == 1
}

// installed retourne la version déjà en place, ou "".
func installed(dir string) string {
	if _, e := os.Stat(filepath.Join(dir, "ChronoClasseur.exe")); e != nil {
		return ""
	}
	k, e := registry.OpenKey(registry.CURRENT_USER, uninstKey, registry.QUERY_VALUE)
	if e != nil {
		return ""
	}
	defer k.Close()
	v, _, _ := k.GetStringValue("DisplayVersion")
	return v
}

// question adapte le message à ce qui est déjà installé.
func question(dir, have string) (string, bool) {
	switch d := newer(version, have); {
	case have == "":
		return pickLang("Installer ChronoClasseur "+version+" sur cet ordinateur ?\n\nTout est inclus : aucune connexion Internet n'est nécessaire.\nAucun droit d'administrateur n'est demandé.\n\nDossier : ", "Install ChronoClasseur "+version+" on this computer?\n\nEverything is included: no Internet connection is needed.\nNo administrator rights are required.\n\nFolder: ") + dir, false
	case d > 0:
		return pickLang("Mettre ChronoClasseur à jour ?\n\nVersion installée : "+have+"\nNouvelle version : "+version+"\n\nVos réglages, vos analyses et vos corrections sont conservés.", "Update ChronoClasseur?\n\nInstalled version: "+have+"\nNew version: "+version+"\n\nYour settings, analyses and corrections are kept."), false
	case d == 0:
		return pickLang("Vous avez déjà cette version de ChronoClasseur ("+version+").\n\nIl n'y a rien à mettre à jour. La réinstaller quand même, pour la réparer ?", "You already have this version of ChronoClasseur ("+version+").\n\nThere is nothing to update. Reinstall it anyway, to repair it?"), true
	}
	return pickLang("Une version plus récente est déjà installée.\n\nVersion installée : "+have+"\nCet installateur : "+version+"\n\nRevenir à l'ancienne version ?", "A newer version is already installed.\n\nInstalled version: "+have+"\nThis installer: "+version+"\n\nGo back to the older version?"), true
}

// closeRunning ferme l'application ouverte, sauf si elle est en plein travail.
func closeRunning(wait time.Duration) bool {
	var inst struct{ Host, Token string }
	if loadJSON(appData(), "instance.json", &inst) == nil && inst.Host != "" {
		cl := http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}}
		for end := time.Now().Add(wait); ; time.Sleep(time.Second) {
			q, _ := http.NewRequest("GET", "http://"+inst.Host+"/api/busy", nil)
			q.Header.Set("X-Cle", inst.Token)
			r, e := cl.Do(q)
			if e != nil {
				break
			}
			b, _ := io.ReadAll(io.LimitReader(r.Body, 20))
			r.Body.Close()
			if strings.TrimSpace(string(b)) != "true" {
				break
			}
			if time.Now().After(end) {
				return false
			}
		}
	}
	killApp()
	return true
}

func killApp() {
	// L'application d'abord : sinon elle croirait à une panne de sa fenêtre et ouvrirait un navigateur.
	for _, a := range [][]string{{"/f", "/im", "ChronoClasseur.exe", "/fi", fmt.Sprintf("PID ne %d", os.Getpid())}, {"/f", "/t", "/im", "ChronoClasseur-fenetre.exe"}} {
		k := exec.Command("taskkill.exe", a...)
		hideWindow(k)
		k.Run()
	}
	time.Sleep(700 * time.Millisecond) // le temps que Windows libère les fichiers
}

// runInstaller lance la mise à jour téléchargée ; elle ferme puis rouvre l'application.
func runInstaller(p string) error { return exec.Command(p, "--maj").Start() }

func install(silent, update bool) {
	dir := installDir()
	if os.Getenv("LOCALAPPDATA") == "" {
		alert("LOCALAPPDATA ?")
		os.Exit(1)
	}
	if !silent && !update {
		if q, defNo := question(dir, installed(dir)); !ask(q, defNo) {
			return
		}
	}
	for !closeRunning(20 * time.Second) {
		if silent || !ask(pickLang("ChronoClasseur est en train de travailler.\n\nAttendez la fin de l'opération, puis cliquez sur OK.", "ChronoClasseur is busy.\n\nWait for it to finish, then click OK."), false) {
			return
		}
	}
	pg := startProgress(pickLang("Installation de ChronoClasseur", "Installing ChronoClasseur"), silent)
	err := unpack(dir, pg.set)
	if err == nil {
		err = register(dir)
	}
	pg.stop()
	if err != nil {
		if !silent {
			alert(pickLang("L'installation n'a pas abouti. Si ChronoClasseur est ouvert, fermez-le et recommencez.\n\n", "Installation did not finish. If ChronoClasseur is open, close it and try again.\n\n") + err.Error())
		}
		os.Exit(1)
	}
	if !silent || update {
		exec.Command(filepath.Join(dir, "ChronoClasseur.exe")).Start()
	}
}

func unpack(dir string, step func(done, total int)) error {
	cr := &counter{r: bytes.NewReader(payload)}
	z, err := zstd.NewReader(cr)
	if err != nil {
		return err
	}
	defer z.Close()
	t := tar.NewReader(z)
	for {
		h, err := t.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		rel := filepath.FromSlash(h.Name)
		if !filepath.IsLocal(rel) || h.Typeflag != tar.TypeReg {
			continue
		}
		p := filepath.Join(dir, rel)
		if err = os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		f, err := os.Create(p)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, t)
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			return err
		}
		step(cr.n, len(payload))
	}
}

type counter struct {
	r io.Reader
	n int
}

func (c *counter) Read(b []byte) (int, error) { n, e := c.r.Read(b); c.n += n; return n, e }

func register(dir string) error {
	exe := filepath.Join(dir, "ChronoClasseur.exe")
	l, err := newLinker()
	if err != nil {
		return err
	}
	defer l.close()
	for _, s := range shortcuts() {
		os.MkdirAll(filepath.Dir(s), 0o755)
		if err = l.make(s, exe, pickLang("Classe vos fichiers par vraie date de création", "Sorts your files by true creation date"), time.Now()); err != nil {
			return err
		}
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, uninstKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	k.SetStringValue("DisplayName", "ChronoClasseur")
	k.SetStringValue("DisplayVersion", version)
	k.SetStringValue("DisplayIcon", exe)
	k.SetStringValue("InstallLocation", dir)
	k.SetStringValue("UninstallString", `"`+exe+`" --desinstaller`)
	k.SetDWordValue("NoModify", 1)
	return k.SetDWordValue("NoRepair", 1)
}

func uninstall(silent bool) {
	dir := installDir()
	exe, _ := os.Executable()
	if !strings.EqualFold(filepath.Dir(exe), dir) {
		return
	}
	if !silent && !ask(pickLang("Désinstaller ChronoClasseur ?\n\nVos fichiers et les raccourcis déjà créés restent en place.", "Uninstall ChronoClasseur?\n\nYour files and the shortcuts already created stay in place."), false) {
		return
	}
	killApp()
	for _, s := range shortcuts() {
		os.Remove(s)
	}
	registry.DeleteKey(registry.CURRENT_USER, uninstKey)
	os.RemoveAll(appData())
	c := exec.Command("cmd.exe")
	c.Dir = os.TempDir()
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000, CmdLine: `cmd.exe /c ping -n 4 127.0.0.1 >nul & rmdir /s /q "` + dir + `" & rmdir /s /q "` + appData() + `"`}
	c.Start()
}

// ---------- Barre de progression de Windows ----------

type progDlg struct {
	o    *comObj
	quit chan struct{}
	val  chan [2]int
	done chan struct{}
}

func startProgress(title string, silent bool) *progDlg {
	p := &progDlg{quit: make(chan struct{}), val: make(chan [2]int, 1), done: make(chan struct{})}
	if silent {
		close(p.done)
		return p
	}
	go func() {
		defer close(p.done)
		l, e := newLinker() // initialise COM sur ce fil
		if e != nil {
			return
		}
		defer l.close()
		cls := windows.GUID{Data1: 0xF8383852, Data2: 0xFCD3, Data3: 0x11d1, Data4: [8]byte{0xA6, 0xB9, 0, 0x60, 0x97, 0xDF, 0x5B, 0xD4}}
		iid := windows.GUID{Data1: 0xEBBC7C04, Data2: 0x315E, Data3: 0x11d2, Data4: [8]byte{0xB6, 0x2F, 0, 0x60, 0x97, 0xDF, 0x5B, 0xD4}}
		var o *comObj
		r, _, _ := coCreate.Call(uintptr(unsafe.Pointer(&cls)), 0, 1, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&o)))
		if int32(r) < 0 || o == nil {
			return
		}
		o.call(5, uintptr(unsafe.Pointer(u16(title))))
		o.call(10, 1, uintptr(unsafe.Pointer(u16(pickLang("Copie des composants…", "Copying components…")))), 0, 0)
		o.call(3, 0, 0, 0x40|0x8, 0) // sans bouton Annuler
		for {
			select {
			case v := <-p.val:
				o.call(8, uintptr(v[0]), uintptr(v[1]))
			case <-p.quit:
				o.call(4)
				o.call(2)
				return
			}
		}
	}()
	return p
}

func (p *progDlg) set(d, t int) {
	select {
	case p.val <- [2]int{d, t}:
	default:
	}
}
func (p *progDlg) stop() { close(p.quit); <-p.done }

// ---------- Fenêtre intégrée ----------

func bundledWindow(url string) error {
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	w := filepath.Join(filepath.Dir(exe), "moteur", "ChronoClasseur-fenetre.exe")
	if _, e = os.Stat(w); e != nil {
		return errors.New("moteur absent")
	}
	c := exec.Command(w)
	if os.Getenv("CHRONO_WINE") != "" {
		c = exec.Command(w, "--no-sandbox", "--disable-gpu", "--in-process-gpu")
	}
	c.Env = append(os.Environ(), "CHRONO_URL="+url, "CHRONO_DATA="+filepath.Join(dataDir, "fenetre"))
	if e = c.Start(); e != nil {
		return e
	}
	// Si la fenêtre s'arrête avant d'avoir affiché l'application, on se rabat sur un navigateur installé.
	go func() {
		start := time.Now()
		gone := make(chan error, 1)
		go func() { gone <- c.Wait() }()
		for {
			select {
			case err := <-gone:
				if seen.Load() == 0 || err != nil && time.Since(start) < time.Minute {
					lastSeen.Store(time.Now().Add(30 * time.Second).UnixNano())
					systemWindow(url)
				}
				return
			case <-time.After(time.Second):
				if seen.Load() == 0 && time.Since(start) > 45*time.Second {
					c.Process.Kill()
				}
			}
		}
	}()
	return nil
}

func special() bool {
	arg, sil, maj := "", false, false
	for _, a := range os.Args[1:] {
		if a == "--silencieux" {
			sil = true
		} else if a == "--maj" {
			maj = true
		} else {
			arg = a
		}
	}
	if payload != nil {
		install(sil, maj)
		return true
	}
	if arg == "--desinstaller" {
		uninstall(sil)
		return true
	}
	return false
}
