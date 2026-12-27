package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestVersions(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{{"1.10.0", "1.9.9", 1}, {"v1.3.0", "1.3.0", 0}, {"1.2", "1.2.1", -1}, {"2.0.0", "1.99", 1}, {"", "1.0", 0}} {
		if g := newer(c.a, c.b); g > 0 != (c.want > 0) || g < 0 != (c.want < 0) {
			t.Errorf("%s / %s : %d", c.a, c.b, g)
		}
	}
}

func TestMiseAJour(t *testing.T) {
	body := []byte("installateur factice")
	h := sha256.Sum256(body)
	sum := hex.EncodeToString(h[:])
	tag, code, host := "v99.0.0", 200, ""
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api":
			w.WriteHeader(code)
			base := host
			if base == "" {
				base = "http://" + r.Host + "/f/"
			}
			fmt.Fprintf(w, `{"tag_name":%q,"body":"x","assets":[{"name":%q,"browser_download_url":%q},{"name":%q,"browser_download_url":%q}]}`, tag, installerName, base+"exe", installerName+".sha256", base+"sum")
		case strings.HasSuffix(r.URL.Path, "sum"):
			fmt.Fprint(w, sum+"  "+installerName)
		default:
			w.Write(body)
		}
	}))
	defer s.Close()
	updateAPI, updateFiles = s.URL+"/api", s.URL+"/f/"
	dir := t.TempDir() + "/maj"
	if e := checkUpdate(); e != nil || !updView().Newer {
		t.Fatal("nouvelle version non détectée", e)
	}
	p, e := downloadUpdate(dir)
	if b, _ := os.ReadFile(p); e != nil || string(b) != string(body) {
		t.Fatal("téléchargement", e)
	}
	body = []byte("fichier falsifié")
	if _, e = downloadUpdate(dir); e == nil {
		t.Fatal("un fichier falsifié a été accepté")
	}
	if _, e := os.Stat(dir); e == nil {
		t.Fatal("le fichier falsifié n'a pas été effacé")
	}
	tag = "v" + version
	if e := checkUpdate(); e != nil || updView().Newer {
		t.Fatal("la même version est annoncée comme nouvelle")
	}
	tag, host = "v99.0.0", "http://ailleurs.example/"
	if checkUpdate() == nil {
		t.Fatal("un téléchargement venant d'ailleurs a été accepté")
	}
	host, code = "", 404
	if e := checkUpdate(); e == nil || !strings.Contains(e.Error(), "publiée") {
		t.Fatal("404", e)
	}
	s.Close()
	if checkUpdate() == nil {
		t.Fatal("hors ligne")
	}
}
