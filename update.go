package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Seule adresse que l'application peut joindre, et seulement si l'utilisateur l'a permis.
var (
	updateAPI   = "https://api.github.com/repos/Sd-tech-Sol/ChronoClasseur/releases/latest"
	updateFiles = "https://github.com/Sd-tech-Sol/ChronoClasseur/releases/download/"
)

const installerName = "ChronoClasseur-Installation.exe"

type updState struct {
	Current string `json:"current"`
	Latest  string `json:"latest"`
	Newer   bool   `json:"newer"`
	Notes   string `json:"notes"`
	Phase   string `json:"phase"` // "", check, download, ready, error
	Done    int64  `json:"done"`
	Total   int64  `json:"total"`
	Error   string `json:"error"`
	Checked string `json:"checked"`

	exe, sum string
}

var upd struct {
	sync.Mutex
	s updState
}

func updView() updState {
	upd.Lock()
	defer upd.Unlock()
	s := upd.s
	s.Current = version
	return s
}

func updEdit(f func(*updState)) {
	upd.Lock()
	f(&upd.s)
	upd.Unlock()
}

var reVer = regexp.MustCompile(`(\d+)\.(\d+)(?:\.(\d+))?`)

// newer compare deux numéros de version : 1.10 est plus récent que 1.9.
func newer(a, b string) int {
	x, y := reVer.FindStringSubmatch(a), reVer.FindStringSubmatch(b)
	if x == nil || y == nil {
		return 0
	}
	for i := 1; i < 4; i++ {
		if d := atoi(x[i]) - atoi(y[i]); d != 0 {
			return d
		}
	}
	return 0
}

func fetch(ctx context.Context, url string, limit int64) ([]byte, int, error) {
	q, e := http.NewRequestWithContext(ctx, "GET", url, nil)
	if e != nil {
		return nil, 0, e
	}
	q.Header.Set("User-Agent", "ChronoClasseur")
	r, e := http.DefaultClient.Do(q)
	if e != nil {
		return nil, 0, e
	}
	defer r.Body.Close()
	b, e := io.ReadAll(io.LimitReader(r.Body, limit))
	return b, r.StatusCode, e
}

func checkUpdate() error {
	fail := func(s string) error {
		updEdit(func(u *updState) { u.Phase, u.Error = "error", s })
		return errors.New(s)
	}
	updEdit(func(u *updState) { u.Phase, u.Error = "check", "" })
	ctx, stop := context.WithTimeout(context.Background(), 12*time.Second)
	defer stop()
	b, code, e := fetch(ctx, updateAPI, 2<<20)
	if e != nil {
		return fail("Pas de connexion Internet, ou GitHub ne répond pas.")
	}
	if code == 404 {
		return fail("Aucune version n'est encore publiée en ligne.")
	}
	var j struct {
		Tag    string `json:"tag_name"`
		Body   string `json:"body"`
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if code != 200 || json.Unmarshal(b, &j) != nil || reVer.FindString(j.Tag) == "" {
		return fail("Réponse inattendue de GitHub. Réessayez plus tard.")
	}
	exe, sum := "", ""
	for _, a := range j.Assets {
		if !strings.HasPrefix(a.URL, updateFiles) {
			continue
		}
		switch a.Name {
		case installerName:
			exe = a.URL
		case installerName + ".sha256":
			sum = a.URL
		}
	}
	n := newer(j.Tag, version) > 0
	if n && (exe == "" || sum == "") {
		return fail("La nouvelle version est annoncée, mais son installateur est incomplet.")
	}
	if r := []rune(j.Body); len(r) > 1500 {
		j.Body = string(r[:1500]) + "…"
	}
	updEdit(func(u *updState) {
		u.Phase, u.Latest, u.Newer, u.Notes, u.exe, u.sum = "", reVer.FindString(j.Tag), n, j.Body, exe, sum
		u.Checked = nowText()
	})
	return nil
}

type meter struct{ n int64 }

func (m *meter) Write(b []byte) (int, error) {
	m.n += int64(len(b))
	n := m.n
	updEdit(func(u *updState) { u.Done = n })
	return len(b), nil
}

// downloadUpdate télécharge l'installateur et refuse tout fichier dont l'empreinte ne correspond pas.
func downloadUpdate(dir string) (string, error) {
	s := updView()
	if !s.Newer || s.exe == "" {
		return "", errors.New("Aucune mise à jour à installer.")
	}
	ctx, stop := context.WithTimeout(context.Background(), time.Hour)
	defer stop()
	b, code, e := fetch(ctx, s.sum, 1000)
	want := strings.ToLower(regexp.MustCompile(`(?i)\b[0-9a-f]{64}\b`).FindString(string(b)))
	if e != nil || code != 200 || want == "" {
		return "", errors.New("Empreinte de la mise à jour introuvable.")
	}
	q, _ := http.NewRequestWithContext(ctx, "GET", s.exe, nil)
	r, e := http.DefaultClient.Do(q)
	if e != nil {
		return "", errors.New("Téléchargement interrompu.")
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return "", fmt.Errorf("Téléchargement refusé (code %d).", r.StatusCode)
	}
	updEdit(func(u *updState) { u.Total, u.Done = r.ContentLength, 0 })
	os.RemoveAll(dir)
	if e = os.MkdirAll(dir, 0o700); e != nil {
		return "", e
	}
	p := filepath.Join(dir, installerName)
	f, e := os.Create(p + ".part")
	if e != nil {
		return "", e
	}
	h := sha256.New()
	_, e = io.Copy(io.MultiWriter(f, h, &meter{}), io.LimitReader(r.Body, 1<<30))
	if e2 := f.Close(); e == nil {
		e = e2
	}
	if e != nil {
		os.RemoveAll(dir)
		return "", errors.New("Téléchargement interrompu.")
	}
	if hex.EncodeToString(h.Sum(nil)) != want {
		os.RemoveAll(dir)
		return "", errors.New("Le fichier téléchargé ne correspond pas à son empreinte : il a été rejeté.")
	}
	return p, os.Rename(p+".part", p)
}

// autoCheck : une vérification par jour au plus, seulement si elle est permise.
func autoCheck() {
	time.Sleep(4 * time.Second)
	confMu.Lock()
	skip := conf.Updates != "on" || conf.LastCheck == time.Now().Format("2006-01-02")
	confMu.Unlock()
	if skip {
		return
	}
	if checkUpdate() == nil {
		confMu.Lock()
		defer confMu.Unlock()
		conf.LastCheck = time.Now().Format("2006-01-02")
		saveJSON(dataDir, "reglages.json", conf)
	} else {
		updEdit(func(u *updState) { u.Phase, u.Error = "", "" }) // hors ligne : aucun message
	}
}
