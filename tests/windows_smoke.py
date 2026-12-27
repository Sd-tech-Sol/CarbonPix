"""End-to-end check of the real installer on a real Windows: install, analyse, shortcuts, duplicates, magazine, window, uninstall."""
import json, os, shutil, subprocess, sys, time, urllib.request as u
from PIL import Image, ImageDraw

INSTALLER, OUT = os.path.abspath(sys.argv[1]), os.path.abspath(sys.argv[2])
os.makedirs(OUT, exist_ok=True)
LOCAL = os.environ["LOCALAPPDATA"]
APP, DATA = os.path.join(LOCAL, "Programs", "ChronoClasseur"), os.path.join(LOCAL, "ChronoClasseur")
EXE = os.path.join(APP, "ChronoClasseur.exe")
PHOTOS = os.path.join(os.environ["TEMP"], "Démo photos")
u.install_opener(u.build_opener(u.ProxyHandler({})))
failed = []

def check(name, ok, info=""):
    print(("ok    " if ok else "FAIL  ") + name, info, flush=True)
    if not ok:
        failed.append(name)

def call(base, key, path, data=None):
    r = u.Request(base + path, data=json.dumps(data).encode() if data is not None else None, headers={"X-Cle": key})
    try:
        return json.loads(u.urlopen(r, timeout=60).read())
    except u.HTTPError as e:
        return json.loads(e.read())

def photo(rel, seed, when=None, size=(1200, 800), q=90):
    p = os.path.join(PHOTOS, rel)
    os.makedirs(os.path.dirname(p), exist_ok=True)
    im = Image.new("RGB", size, (seed * 37 % 200 + 30, seed * 91 % 200 + 30, 120))
    d = ImageDraw.Draw(im)
    for i in range(12):
        x, y, r = (seed * 131 + i * 173) % size[0], (seed * 71 + i * 97) % size[1], 60 + (seed * i * 13) % 160
        d.ellipse([x - r, y - r, x + r, y + r], fill=((i * 61 + seed * 17) % 255, (i * 29 + seed * 83) % 255, (i * 101) % 255))
    ex = Image.Exif()
    if when:
        ex[0x10F], ex[0x110], ex[0x132] = "Canon", "Canon EOS R6", when
        ex.get_ifd(0x8769)[0x9003] = when
    im.save(p, quality=q, exif=ex)
    return p

shutil.rmtree(PHOTOS, ignore_errors=True)
for i in range(5):
    photo(f"Été/IMG_{i+1:04d}.jpg", i + 1, f"2021:07:18 16:0{i}:00")
photo("Reçues/20190704_153012.jpg", 40)
photo("Reçues/sans date.jpg", 41)
shutil.copy2(os.path.join(PHOTOS, "Été", "IMG_0001.jpg"), os.path.join(PHOTOS, "Reçues", "copie.jpg"))
Image.open(os.path.join(PHOTOS, "Été", "IMG_0003.jpg")).resize((600, 400)).save(os.path.join(PHOTOS, "Reçues", "petite.jpg"), quality=80)

r = subprocess.run([INSTALLER, "--silencieux"], timeout=300)
check("silent install", r.returncode == 0 and os.path.exists(EXE))
check("installing again is harmless", subprocess.run([INSTALLER, "--silencieux"], timeout=300).returncode == 0)

B, K = "http://127.0.0.1:8791", "test"
srv = subprocess.Popen([EXE], env=dict(os.environ, CHRONO_TEST="127.0.0.1:8791"))
for _ in range(120):
    try:
        call(B, K, "/api/hello"); break
    except Exception:
        time.sleep(0.5)
A = lambda p, d=None: call(B, K, p, d)

def wait():
    time.sleep(0.3)
    for _ in range(600):
        if A("/api/busy") is False:
            with u.urlopen(u.Request(B + "/api/events", headers={"X-Cle": K}), timeout=20) as r:
                return json.loads(r.readline().decode()[6:])["text"]
        time.sleep(0.2)
    raise SystemExit("busy for too long")

print(A("/api/browse?path=")["dirs"])
A("/api/scan", {"folders": [PHOTOS], "visual": True, "mode": "update"}); print(wait())
items = {i["n"]: i for i in A("/api/items")["items"]}
check("all files found", len(items) == 9, len(items))
check("EXIF date is reliable", items["IMG_0001.jpg"]["c"].startswith("2021-07-18T16:00") and items["IMG_0001.jpg"]["lv"] == 3)
check("name-only date is deduced", items["20190704_153012.jpg"]["c"] == "2019-07-04T15:30:12" and items["20190704_153012.jpg"]["lv"] == 2)
check("undated file is to check", items["sans date.jpg"]["lv"] == 1)
check("identical copy", items["copie.jpg"].get("dup", 0) > 0 and items["copie.jpg"]["dup"] == items["IMG_0001.jpg"]["dup"])
check("resized version", items["petite.jpg"].get("near", 0) > 0 and items["petite.jpg"]["near"] == items["IMG_0003.jpg"].get("near") and items["IMG_0003.jpg"].get("best"))

dest = os.path.join(os.environ["TEMP"], "Raccourcis démo")
shutil.rmtree(dest, ignore_errors=True)
A("/api/title", {"IDs": [i["id"] for n, i in items.items() if n.startswith("IMG_")], "Title": "Camping été 2021"}); wait()
A("/api/links", {"dest": dest, "trees": {t: True for t in ("date", "moments", "check", "dups", "near")}, "gap": 60, "strict": True}); print(wait())
links = [os.path.join(d, f) for d, _, fs in os.walk(dest) for f in fs if f.endswith(".lnk")]
album = sorted(l for l in links if "00 - Mes albums" in l or "00 - My albums" in l)
check("album shortcuts", len(album) == 5, album[:1])
ps = "$s=(New-Object -ComObject WScript.Shell).CreateShortcut($env:LNK); [Console]::OutputEncoding=[Text.Encoding]::UTF8; $s.TargetPath"
t = subprocess.run(["powershell", "-NoProfile", "-Command", ps], env=dict(os.environ, LNK=album[0]), capture_output=True).stdout.decode("utf-8").strip()
check("Windows resolves the shortcut to the original", t.lower().endswith("img_0001.jpg") and os.path.exists(t), t)
check("shortcut carries the real date", time.localtime(os.path.getmtime(album[0]))[:3] == (2021, 7, 18))

A("/api/delete", {"IDs": [items["copie.jpg"]["id"]], "Permanent": False}); print(wait())
check("duplicate sent to the Recycle Bin", not os.path.exists(os.path.join(PHOTOS, "Reçues", "copie.jpg")) and os.path.exists(os.path.join(PHOTOS, "Été", "IMG_0001.jpg")))
A("/api/magazine", {"IDs": [i["id"] for n, i in items.items() if n.startswith("IMG_")], "Title": "Camping été 2021", "Captions": True}); msg = wait(); print(msg)
check("PDF magazine", "Magazine" in msg)
A("/api/scan", {"folders": [PHOTOS], "visual": True, "mode": "open"}); msg = wait(); print(msg)
check("reopen without rereading", msg.startswith("Résultats du"))
srv.kill(); subprocess.run(["taskkill", "/f", "/im", "ChronoClasseur.exe"], capture_output=True); time.sleep(2)

# The real window
shot = os.path.join(OUT, "window.png")
p = subprocess.Popen([EXE], env=dict(os.environ, CHRONO_SHOT=shot))
for _ in range(60):
    time.sleep(1)
    if os.path.exists(shot) and os.path.getsize(shot) > 5000:
        break
check("the window opens and draws", os.path.exists(shot) and os.path.getsize(shot) > 5000)
tasks = subprocess.run(["tasklist"], capture_output=True, text=True, errors="replace").stdout
check("the bundled window is the one running", "ChronoClasseur-fenetre" in tasks or "ChronoClasseur-fene" in tasks)
check("app still running", p.poll() is None)
subprocess.run(["taskkill", "/im", "ChronoClasseur-fenetre.exe"], capture_output=True)  # same as clicking the X
for _ in range(30):
    time.sleep(1)
    if p.poll() is not None:
        break
check("closing the window ends the app", p.poll() is not None)

subprocess.Popen([EXE]); time.sleep(12)  # uninstalling while the app is open
subprocess.run([EXE, "--desinstaller", "--silencieux"], timeout=60); time.sleep(12)
check("uninstall removes the program", not os.path.exists(EXE) and not os.path.exists(DATA), [d for d in (APP, DATA) if os.path.exists(d)])
check("uninstall keeps the photos", len(os.listdir(os.path.join(PHOTOS, "Été"))) == 5)
sys.exit(1 if failed else 0)
