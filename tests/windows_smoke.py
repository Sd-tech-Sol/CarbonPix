"""End-to-end check of the real installer on a real Windows: take over from the old name, install, analyse, data sheets, live updates, shortcuts, duplicates, magazine, window, uninstall."""
import json, os, shutil, subprocess, sys, time, urllib.request as u
from PIL import Image, ImageDraw

INSTALLER, OUT = os.path.abspath(sys.argv[1]), os.path.abspath(sys.argv[2])
os.makedirs(OUT, exist_ok=True)
LOCAL = os.environ["LOCALAPPDATA"]
APP, DATA = os.path.join(LOCAL, "Programs", "CarbonPix"), os.path.join(LOCAL, "CarbonPix")
EXE = os.path.join(APP, "CarbonPix.exe")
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

def start(exe, var, base):
    p = subprocess.Popen([exe], env=dict(os.environ, **{var: base[7:]}))
    for _ in range(120):
        try:
            call(base, "test", "/api/hello"); break
        except Exception:
            time.sleep(0.5)
    return p

B, K = "http://127.0.0.1:8791", "test"
A = lambda p, d=None: call(B, K, p, d)

def prog():
    with u.urlopen(u.Request(B + "/api/events", headers={"X-Cle": K}), timeout=20) as r:
        return json.loads(r.readline().decode()[6:])

def wait():
    time.sleep(0.3)
    for _ in range(600):
        if A("/api/busy") is False:
            return prog()["text"]
        time.sleep(0.2)
    raise SystemExit("busy for too long")

# The previous version had another name: its albums and settings must follow.
OLD = os.path.join(os.environ["TEMP"], "old.exe")
u.build_opener()  # default proxy-free opener is already installed
with u.urlopen("https://github.com/Sd-tech-Sol/ChronoClasseur/releases/download/v1.3.1/ChronoClasseur-Installation.exe", timeout=300) as src, open(OLD, "wb") as f:
    shutil.copyfileobj(src, f)
subprocess.run([OLD, "--silencieux"], timeout=300)
OLDAPP = os.path.join(LOCAL, "Programs", "ChronoClasseur")
srv = start(os.path.join(OLDAPP, "ChronoClasseur.exe"), "CHRONO_TEST", B)
A("/api/scan", {"folders": [PHOTOS], "visual": True, "mode": "update"}); print("old version:", wait())
A("/api/title", {"IDs": [i["id"] for i in A("/api/items")["items"] if i["n"] == "IMG_0005.jpg"], "Title": "Ancien album"}); wait()

r = subprocess.run([INSTALLER, "--silencieux"], timeout=300)  # while the old one is still open
check("old program removed", not os.path.exists(OLDAPP))
check("old data taken over", not os.path.exists(os.path.join(LOCAL, "ChronoClasseur")) and os.path.exists(os.path.join(DATA, "reglages.json")))
check("silent install", r.returncode == 0 and os.path.exists(EXE))
check("installing again is harmless", subprocess.run([INSTALLER, "--silencieux"], timeout=300).returncode == 0)

srv = start(EXE, "CARBON_TEST", B)
A("/api/scan", {"folders": [PHOTOS], "visual": True, "mode": "open"}); print(wait())
check("album kept after the change of name", [i.get("ti") for i in A("/api/items")["items"] if i["n"] == "IMG_0005.jpg"] == ["Ancien album"])
time.sleep(3); wait()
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
o = A("/api/spec?lang=en&id=%d" % items["IMG_0001.jpg"]["id"])
rows = {x["l"]: x["v"] for c in o["secs"] for x in c["rows"]}
check("data sheet", rows.get("Resolution", "").startswith("1200 × 800") and "Sharpness" in rows and rows.get("Estimated JPEG quality", "").startswith("90"), o["chips"])

def follows(name, act, ok):
    n = prog()["rev"]; act()
    for _ in range(80):
        time.sleep(0.5)
        if A("/api/busy") is False and prog()["rev"] != n:
            break
    time.sleep(1); msg = wait()
    check(name, ok({i["n"]: i for i in A("/api/items")["items"]}), msg)

lnk = lambda: [f for _, _, fs in os.walk(dest) for f in fs if f.endswith(".lnk")]
n0 = len(lnk())
follows("a new photo appears by itself", lambda: photo("Reçues/20200101_101010.jpg", 77), lambda m: "20200101_101010.jpg" in m and len(lnk()) > n0)
follows("a renamed photo keeps its album", lambda: os.rename(os.path.join(PHOTOS, "Été", "IMG_0002.jpg"), os.path.join(PHOTOS, "Été", "plage.jpg")), lambda m: m.get("plage.jpg", {}).get("ti") == "Camping été 2021" and "IMG_0002.jpg" not in m)
os.rename(os.path.join(PHOTOS, "Été", "plage.jpg"), os.path.join(PHOTOS, "Été", "IMG_0002.jpg")); time.sleep(8); wait()
follows("a deleted photo leaves with its shortcuts", lambda: os.remove(os.path.join(PHOTOS, "Reçues", "20200101_101010.jpg")), lambda m: "20200101_101010.jpg" not in m and len(lnk()) == n0)
A("/api/sheets", {"IDs": [i["id"] for i in items.values()], "Lang": "fr"}); print(wait())
sheets = [os.path.join(d, f) for d, _, fs in os.walk(os.path.expanduser("~")) if "CarbonPix - fiches" in d for f in fs if f.endswith((".txt", ".csv"))]
check("saved data sheets", len(sheets) == 10, len(sheets))
album = sorted(os.path.join(d, f) for d, _, fs in os.walk(dest) for f in fs if f.endswith(".lnk") and "Camping" in d and "00 - " in d)
t = subprocess.run(["powershell", "-NoProfile", "-Command", ps], env=dict(os.environ, LNK=album[0]), capture_output=True).stdout.decode("utf-8").strip()
check("Windows resolves the shortcut to the original", t.lower().endswith("img_0001.jpg") and os.path.exists(t), t)
check("shortcut carries the real date", time.localtime(os.path.getmtime(album[0]))[:3] == (2021, 7, 18))

A("/api/delete", {"IDs": [items["copie.jpg"]["id"]], "Permanent": False}); print(wait())
check("duplicate sent to the Recycle Bin", not os.path.exists(os.path.join(PHOTOS, "Reçues", "copie.jpg")) and os.path.exists(os.path.join(PHOTOS, "Été", "IMG_0001.jpg")))
# A photo from another day joins a group: shortcuts and magazine follow, the original does not move.
v, near = items["20190704_153012.jpg"], items["IMG_0002.jpg"]
A("/api/place", [{"id": v["id"], "pos": near["cu"] + 1, "pc": near["c"], "title": "Camping été 2021"}]); time.sleep(4); print(wait())
here = [(d, f) for d, _, fs in os.walk(dest) for f in fs if "(placé ici)" in f]
check("a moved photo joins the album and the moment", len(here) == 2 and all("Camping été 2021" in d and f.startswith("2021-07-18 16h01m00") for d, f in here), here)
t = subprocess.run(["powershell", "-NoProfile", "-Command", ps], env=dict(os.environ, LNK=os.path.join(*here[0])), capture_output=True).stdout.decode("utf-8").strip() if here else ""
check("its original stayed in place", t.lower().endswith("20190704_153012.jpg") and os.path.exists(os.path.join(PHOTOS, "Reçues", "20190704_153012.jpg")), t)
A("/api/place", [{"id": v["id"], "pos": 0, "pc": "", "title": ""}]); time.sleep(4); wait()
check("and it can go back", not [f for f in lnk() if "(placé ici)" in f])

# A file chosen by hand goes too, even when no copy of it is known; the other files stay.
one = os.path.join(PHOTOS, "Reçues", "sans date.jpg")
r = A("/api/delete", {"IDs": [items["sans date.jpg"]["id"]], "Permanent": False}); wait()
check("no manual deletion without the explicit choice", os.path.exists(one), r)
n1 = sum(len(f) for _, _, f in os.walk(PHOTOS))
A("/api/delete", {"IDs": [items["sans date.jpg"]["id"]], "Permanent": False, "Any": True}); print(wait())
check("a file chosen by hand goes to the Recycle Bin", not os.path.exists(one) and sum(len(f) for _, _, f in os.walk(PHOTOS)) == n1 - 1)
b = subprocess.run(["powershell", "-NoProfile", "-Command", "[Console]::OutputEncoding=[Text.Encoding]::UTF8; (New-Object -ComObject Shell.Application).NameSpace(10).Items() | % { $_.Name }"], capture_output=True).stdout.decode("utf-8", "replace")
check("it can be restored from the Recycle Bin", "sans date" in b, b.split())
check("its shortcuts are gone", not [f for f in lnk() if "sans date" in f])
r = A("/api/open", {"id": items["IMG_0001.jpg"]["id"], "link": True})
check("show the shortcut in its folder", not (isinstance(r, dict) and r.get("error")), r)
A("/api/magazine", {"IDs": [i["id"] for n, i in items.items() if n.startswith("IMG_")], "Title": "Camping été 2021", "Captions": True, "All": True, "Desk": True, "Cover": items["IMG_0004.jpg"]["id"]}); msg = wait(); print(msg)
check("PDF magazine", "Magazine" in msg)
ps2 = """[Console]::OutputEncoding=[Text.Encoding]::UTF8; Add-Type -AssemblyName System.Drawing
$l=Join-Path ([Environment]::GetFolderPath('Desktop')) ([string][char]67+'amping '+[char]233+'t'+[char]233+' 2021.lnk')
$s=(New-Object -ComObject WScript.Shell).CreateShortcut($l); $i=$s.IconLocation -replace ',0$',''
$s.TargetPath; $i; (New-Object System.Drawing.Icon($i,48,48)).ToBitmap().Save($env:OUTP)
Add-Type -ReferencedAssemblies System.Drawing 'using System;using System.Runtime.InteropServices;public class Sh{[StructLayout(LayoutKind.Sequential,CharSet=CharSet.Unicode)]public struct I{public IntPtr h;public int i;public uint a;[MarshalAs(UnmanagedType.ByValTStr,SizeConst=260)]public string d;[MarshalAs(UnmanagedType.ByValTStr,SizeConst=80)]public string t;}[DllImport("shell32.dll",CharSet=CharSet.Unicode)]public static extern IntPtr SHGetFileInfo(string p,uint a,ref I f,uint c,uint g);}'
$f=New-Object Sh+I; [void][Sh]::SHGetFileInfo($l,0,[ref]$f,[uint32][Runtime.InteropServices.Marshal]::SizeOf($f),0x100); [System.Drawing.Icon]::FromHandle($f.h).ToBitmap().Save($env:OUTP+'.shell.png')"""
ico = os.path.join(OUT, "icon.png")
t = subprocess.run(["powershell", "-NoProfile", "-Command", ps2], env=dict(os.environ, OUTP=ico), capture_output=True)
o = t.stdout.decode("utf-8", "replace").split("\r\n")
check("desktop shortcut opens the PDF", o[0].endswith("Camping été 2021.pdf") and os.path.exists(o[0]), o)
def avg(p, box=None):
    im = Image.open(p).convert("RGB"); w, h = im.size
    return im.crop(box or (w // 8, h // 8, w - w // 8, h - h // 8)).resize((1, 1), Image.BOX).getpixel((0, 0))
want = avg(os.path.join(PHOTOS, "Été", "IMG_0004.jpg"), (250, 50, 950, 750))
for n, p in (("icon shows the chosen photo", ico), ("Windows draws that photo on the shortcut", ico + ".shell.png")):
    got = avg(p) if os.path.exists(p) else None
    check(n, got and max(abs(a - b) for a, b in zip(got, want)) < 16, (got, want, t.stderr.decode("utf-8", "replace")[-300:]))
A("/api/scan", {"folders": [PHOTOS], "visual": True, "mode": "open"}); msg = wait(); print(msg)
check("reopen without rereading", msg.startswith("Résultats du"))
srv.kill(); subprocess.run(["taskkill", "/f", "/im", "CarbonPix.exe"], capture_output=True); time.sleep(2)

# The real window
shot = os.path.join(OUT, "window.png")
p = subprocess.Popen([EXE], env=dict(os.environ, CARBON_SHOT=shot))
for _ in range(60):
    time.sleep(1)
    if os.path.exists(shot) and os.path.getsize(shot) > 5000:
        break
check("the window opens and draws", os.path.exists(shot) and os.path.getsize(shot) > 5000)
tasks = subprocess.run(["tasklist"], capture_output=True, text=True, errors="replace").stdout
check("the bundled window is the one running", "CarbonPix-fenetre" in tasks or "CarbonPix-fene" in tasks)
check("app still running", p.poll() is None)
subprocess.run(["taskkill", "/im", "CarbonPix-fenetre.exe"], capture_output=True)  # same as clicking the X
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
