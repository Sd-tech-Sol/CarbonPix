// Fenêtre de ChronoClasseur : affiche l'application locale et refuse tout le reste du réseau.
const { app, BrowserWindow, Menu, session, nativeTheme } = require('electron');
const path = require('path');
const url = process.env.CHRONO_URL || '';
const m = /^http:\/\/127\.0\.0\.1:(\d+)\//.exec(url);
if (!m) app.exit(1);
const origin = `http://127.0.0.1:${m[1]}`;
app.setPath('userData', process.env.CHRONO_DATA);
app.setAppUserModelId('ChronoClasseur');
app.commandLine.appendSwitch('host-resolver-rules', 'MAP * ~NOTFOUND , EXCLUDE 127.0.0.1');
app.commandLine.appendSwitch('no-proxy-server');
app.commandLine.appendSwitch('disable-background-networking');
app.commandLine.appendSwitch('disable-component-update');
app.commandLine.appendSwitch('disable-http-cache');
let win;
if (!app.requestSingleInstanceLock({ url })) app.quit();
else {
  app.on('second-instance', (e, a, d, data) => {
    if (!win) return;
    if (win.isMinimized()) win.restore();
    win.focus();
    if (data && data.url && new URL(data.url).origin !== new URL(win.webContents.getURL()).origin) { app.relaunch(); app.quit(); }
  });
  app.whenReady().then(() => {
    Menu.setApplicationMenu(null);
    nativeTheme.themeSource = 'dark';
    const s = session.defaultSession;
    s.setSpellCheckerEnabled(false);
    s.webRequest.onBeforeRequest((d, cb) => cb({ cancel: !(d.url.startsWith(origin + '/') || d.url.startsWith('data:') || d.url.startsWith('devtools:')) }));
    s.setPermissionRequestHandler((w, p, cb) => cb(p === 'fullscreen')); // plein écran du diaporama
    s.setPermissionCheckHandler((w, p) => p === 'fullscreen');
    win = new BrowserWindow({ width: 1440, height: 920, minWidth: 720, minHeight: 520, backgroundColor: '#070a12', show: false, title: 'ChronoClasseur', icon: path.join(__dirname, 'icone.ico'),
      webPreferences: { sandbox: true, contextIsolation: true, nodeIntegration: false, spellcheck: false } });
    win.once('ready-to-show', () => win.show());
    win.webContents.setWindowOpenHandler(() => ({ action: 'deny' }));
    win.webContents.on('will-navigate', (e, u) => { if (!u.startsWith(origin + '/')) e.preventDefault(); });
    win.loadURL(url);
    if (process.env.CHRONO_SHOT) setTimeout(async () => { require('fs').writeFileSync(process.env.CHRONO_SHOT, (await win.webContents.capturePage()).toPNG()); }, 9000);
  });
  app.on('window-all-closed', () => app.quit());
}
