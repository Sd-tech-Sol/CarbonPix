package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var exifCmd []string // commande de base pour lancer ExifTool

// installExif extrait la copie intégrée d'ExifTool (aucun téléchargement).
func installExif(zipData []byte, dir string) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(zipData), int64(len(zipData)))
	if err != nil {
		return "", err
	}
	for _, f := range zr.File {
		p := filepath.Join(dir, filepath.FromSlash(f.Name))
		if !strings.HasPrefix(p, dir) || f.FileInfo().IsDir() {
			continue
		}
		if st, e := os.Stat(p); e == nil && st.Size() == int64(f.UncompressedSize64) {
			continue
		}
		os.MkdirAll(filepath.Dir(p), 0o755)
		r, err := f.Open()
		if err != nil {
			return "", err
		}
		b, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			return "", err
		}
		if err = os.WriteFile(p, b, 0o755); err != nil {
			return "", err
		}
	}
	return filepath.Join(dir, "exiftool.exe"), nil
}

type exifProc struct {
	cmd *exec.Cmd
	in  io.WriteCloser
	out *bufio.Reader
	n   int
}

func startExif() (*exifProc, error) {
	args := append(append([]string{}, exifCmd[1:]...), "-stay_open", "True", "-@", "-")
	c := exec.Command(exifCmd[0], args...)
	hideWindow(c)
	in, err := c.StdinPipe()
	if err != nil {
		return nil, err
	}
	o, err := c.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = c.Start(); err != nil {
		return nil, err
	}
	return &exifProc{cmd: c, in: in, out: bufio.NewReaderSize(o, 1<<16)}, nil
}

func (p *exifProc) close() {
	if p == nil {
		return
	}
	io.WriteString(p.in, "-stay_open\nFalse\n")
	p.in.Close()
	done := make(chan struct{})
	go func() { p.cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		p.cmd.Process.Kill()
	}
}

func (p *exifProc) run(args []string, timeout time.Duration) ([]byte, error) {
	p.n++
	tm := time.AfterFunc(timeout, func() { p.cmd.Process.Kill() })
	defer tm.Stop()
	if _, err := fmt.Fprintf(p.in, "%s\n-execute%d\n", strings.Join(args, "\n"), p.n); err != nil {
		return nil, err
	}
	mark := []byte(fmt.Sprintf("{ready%d}", p.n))
	var buf bytes.Buffer
	for {
		l, err := p.out.ReadBytes('\n')
		if i := bytes.Index(l, mark); i >= 0 && len(bytes.TrimSpace(l[i+len(mark):])) == 0 {
			buf.Write(l[:i])
			return buf.Bytes(), nil
		}
		buf.Write(l)
		if err != nil {
			return nil, errors.New("exiftool s'est arrêté")
		}
	}
}

var commonArgs = []string{"-charset", "filename=utf8", "-api", "LargeFileSupport=1", "-api", "WindowsLongPath=1", "-m", "-q"}

var scanTags = []string{"DateTimeOriginal", "CreateDate", "CreationDate", "ModifyDate", "MetadataDate", "MediaCreateDate", "ContentCreateDate", "SubSecTimeOriginal", "SubSecTimeDigitized",
	"OffsetTimeOriginal", "OffsetTimeDigitized", "DateCreated", "TimeCreated", "CreationTime", "RecordingTime", "XMP-dc:Date", "GPSDateTime",
	"Make", "Model", "AndroidMake", "AndroidModel", "AndroidVersion", "DeviceManufacturer", "DeviceModelName", "UniqueCameraModel", "CameraModelName", "SerialNumber", "InternalSerialNumber", "LensModel", "LensID", "Software", "CreatorTool", "Producer", "Encoder", "FileSource",
	"Artist", "Creator", "Author", "By-line", "OwnerName", "CameraOwnerName", "Copyright", "LastModifiedBy", "PersonInImage", "RegionName", "SpecialInstructions", "DigitalSourceType",
	"Composite:GPSLatitude#", "Composite:GPSLongitude#", "Composite:GPSAltitude#", "Geolocation*", "City", "State", "Country", "Location", "Sub-location",
	"ImageWidth", "ImageHeight", "Duration", "MIMEType", "Title", "FNumber", "ExposureTime", "ISO", "FocalLength",
	"BurstUUID", "BurstID", "ContentIdentifier", "MediaGroupUUID", "PhotoIdentifier", "ImageUniqueID", "MediaUniqueID", "DocumentID", "OriginalDocumentID", "DerivedFromDocumentID", "JPEGDigest", "JPEGQualityEstimate",
	"HandlerVendorID", "CompressorName", "CompressorID", "MajorBrand", "VideoFrameRate", "FrameRate", "AudioFormat", "AudioCodecID", "AudioCodec", "AudioEncoding", "AudioChannels", "AudioSampleRate", "VideoCodecID", "VideoCodec", "AvgBitrate", "Rotation",
	"GPSImgDirection", "GPSSpeed", "GPSSpeedRef", "GPSHPositioningError", "OffsetTime", "TimeZone", "ShutterCount", "ImageNumber", "FileNumber", "Flash", "ExposureProgram", "SceneCaptureType", "SceneType", "SubjectDistance", "FocusDistance", "DigitalZoomRatio", "FocalLengthIn35mmFormat", "CameraTemperature", "Orientation", "HostComputer", "ProfileDescription", "ColorSpace", "HistorySoftwareAgent", "HistoryAction", "Subject", "Keywords", "Rating", "ObjectName", "Headline", "ImageDescription", "Description", "Caption-Abstract", "UserComment", "XMPToolkit", "Error"}

func scanArgs(files []string) []string {
	a := append([]string{"-j", "-a", "-G1", "-api", "geolocation"}, commonArgs...)
	for _, t := range scanTags {
		a = append(a, "-"+t)
	}
	return append(a, files...)
}

func normPath(p string) string { return strings.ReplaceAll(p, "\\", "/") }

func parseScan(b []byte) map[string]Tags {
	var arr []map[string]any
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	res := map[string]Tags{}
	if d.Decode(&arr) != nil {
		return res
	}
	for _, m := range arr {
		t := Tags{}
		for k, v := range m {
			switch x := v.(type) {
			case []any:
				var s []string
				for _, y := range x {
					s = append(s, fmt.Sprint(y))
				}
				t[k] = strings.Join(s, ", ")
			default:
				t[k] = fmt.Sprint(x)
			}
		}
		res[normPath(t["SourceFile"])] = t
	}
	return res
}

// readBatch lit un lot; si un fichier fait planter l'outil, on reprend fichier par fichier.
func readBatch(p **exifProc, files []string) map[string]Tags {
	res := map[string]Tags{}
	try := func(fs []string) bool {
		if *p == nil {
			np, err := startExif()
			if err != nil {
				return false
			}
			*p = np
		}
		b, err := (*p).run(scanArgs(fs), time.Duration(30+10*len(fs))*time.Second)
		if err != nil {
			(*p).cmd.Process.Kill()
			(*p).cmd.Wait()
			*p = nil
			return false
		}
		for k, v := range parseScan(b) {
			res[k] = v
		}
		return true
	}
	if !try(files) && len(files) > 1 {
		for _, f := range files {
			try([]string{f})
		}
	}
	return res
}

// Processus réservé aux demandes de l'interface (fiche complète, aperçus RAW).
var ui struct {
	sync.Mutex
	p *exifProc
}

func uiExif(args []string) ([]byte, error) {
	ui.Lock()
	defer ui.Unlock()
	if ui.p == nil {
		p, err := startExif()
		if err != nil {
			return nil, err
		}
		ui.p = p
	}
	b, err := ui.p.run(args, 45*time.Second)
	if err != nil {
		ui.p.cmd.Process.Kill()
		ui.p.cmd.Wait()
		ui.p = nil
	}
	return b, err
}
