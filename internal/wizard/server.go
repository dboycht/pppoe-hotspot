package wizard

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/dboycht/pppoe-hotspot/experiments"
	"github.com/dboycht/pppoe-hotspot/internal/diagnostic"
)

//go:embed index.html
var pageHTML string

//go:embed style.css
var styleCSS string

//go:embed capture.js
var captureJS string

var pageTemplate = template.Must(template.New("wizard").Parse(pageHTML))

type App struct {
	capture func() (diagnostic.Report, error)
	quit    func()
	host    string
	base    string

	mu        sync.Mutex
	snapshots map[Scenario]Snapshot
	revision  map[Scenario]uint64
	capturing bool
}

func New(host string, capture func() (diagnostic.Report, error), quit func()) (*App, error) {
	var token [24]byte
	if _, err := rand.Read(token[:]); err != nil {
		return nil, err
	}
	return &App{
		host: host, base: "/" + hex.EncodeToString(token[:]), capture: capture, quit: quit,
		snapshots: make(map[Scenario]Snapshot), revision: make(map[Scenario]uint64),
	}, nil
}

func (app *App) URL() string {
	return "http://" + app.host + app.base + "/"
}

type slotView struct {
	Key      Scenario
	Title    string
	Guide    string
	Loaded   bool
	Snapshot Snapshot
}

type view struct {
	Base       string
	Demo       bool
	PlanView   bool
	Notice     string
	Slots      []slotView
	Comparison Comparison
	Plan       plan
}

func (app *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
	if r.Host != app.host || !strings.HasPrefix(r.URL.Path, app.base+"/") {
		http.NotFound(w, r)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, app.base)
	demo := r.URL.Query().Get("demo") == "1"
	switch r.Method {
	case http.MethodGet:
		app.get(w, r, path, demo)
	case http.MethodPost:
		if !app.acceptOrigin(r) {
			http.Error(w, "This action must come from the local wizard.", http.StatusForbidden)
			return
		}
		app.post(w, r, path)
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Unsupported request method.", http.StatusMethodNotAllowed)
	}
}

func (app *App) acceptOrigin(r *http.Request) bool {
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return false
	}
	origin := r.Header.Get("Origin")
	return origin == "" || origin == "http://"+app.host
}

func (app *App) get(w http.ResponseWriter, r *http.Request, path string, demo bool) {
	switch path {
	case "/style.css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		io.WriteString(w, styleCSS)
	case "/capture.js":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		io.WriteString(w, captureJS)
	case "/", "/plan":
		app.render(w, demo, path == "/plan", noticeText(r.URL.Query().Get("status")), http.StatusOK)
	case "/plan.txt":
		p := previewPlan(app.snapshotCopy(demo), demo)
		attachment(w, "text/plain; charset=utf-8", "pppoe-experiment-plan.txt")
		io.WriteString(w, p.text())
	case "/report.json":
		slot, valid := scenario(r.URL.Query().Get("slot"))
		snapshot, found := app.snapshotCopy(demo)[slot]
		if !valid || !found {
			http.NotFound(w, r)
			return
		}
		attachment(w, "application/json; charset=utf-8", "pppoe-"+string(slot)+".json")
		encoder := json.NewEncoder(w)
		encoder.SetIndent("", "  ")
		encoder.Encode(snapshot.Report)
	case "/winrt-preflight.ps1", "/sharing-preflight.ps1":
		name := strings.TrimPrefix(path, "/")
		script, err := experiments.Files.ReadFile(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		attachment(w, "text/plain; charset=utf-8", name)
		w.Write(script)
	default:
		http.NotFound(w, r)
	}
}

func attachment(w http.ResponseWriter, mime, name string) {
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
}

func (app *App) post(w http.ResponseWriter, r *http.Request, path string) {
	if path == "/quit" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, "PPPoE Hotspot wizard closed. You can close this tab.\n")
		if app.quit != nil {
			app.quit()
		}
		return
	}
	slot, valid := scenario(r.URL.Query().Get("slot"))
	if !valid {
		http.NotFound(w, r)
		return
	}
	var status string
	switch path {
	case "/capture":
		status = app.captureSlot(slot)
	case "/import":
		status = app.importSlot(w, r, slot)
	case "/clear":
		app.mu.Lock()
		delete(app.snapshots, slot)
		app.revision[slot]++
		app.mu.Unlock()
		status = "cleared"
	case "/observe":
		status = app.observeSlot(w, r, slot)
	default:
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, app.base+"/?status="+url.QueryEscape(status), http.StatusSeeOther)
}

func (app *App) captureSlot(slot Scenario) string {
	app.mu.Lock()
	if app.capturing {
		app.mu.Unlock()
		return "capture-busy"
	}
	app.capturing = true
	revision := app.revision[slot]
	app.mu.Unlock()

	r, err := app.capture()

	app.mu.Lock()
	defer app.mu.Unlock()
	app.capturing = false
	if errors.Is(err, diagnostic.ErrWindowsRequired) {
		return "requires-windows"
	}
	if err != nil {
		return "capture-failed"
	}
	if app.revision[slot] != revision {
		return "capture-stale"
	}
	app.snapshots[slot] = Snapshot{Report: r, Source: "Live capture", HTTPS: "unknown", Hotspot: "unknown"}
	app.revision[slot]++
	return "captured"
}

func (app *App) importSlot(w http.ResponseWriter, r *http.Request, slot Scenario) string {
	r.Body = http.MaxBytesReader(w, r.Body, diagnostic.MaxReportBytes+8192)
	reader, err := r.MultipartReader()
	if err != nil {
		return "bad-import"
	}
	part, err := reader.NextPart()
	if err != nil || part.FormName() != "report" || part.FileName() == "" {
		return "bad-import"
	}
	result, err := diagnostic.Import(part)
	if errors.Is(err, diagnostic.ErrReportSize) {
		return "large-import"
	}
	if err != nil {
		return "bad-import"
	}
	if _, err := reader.NextPart(); err != io.EOF {
		return "bad-import"
	}
	app.mu.Lock()
	app.snapshots[slot] = Snapshot{Report: result, Source: "Imported JSON", HTTPS: "unknown", Hotspot: "unknown"}
	app.revision[slot]++
	app.mu.Unlock()
	return "imported"
}

func (app *App) observeSlot(w http.ResponseWriter, r *http.Request, slot Scenario) string {
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	if err := r.ParseForm(); err != nil {
		return "bad-observation"
	}
	https, hotspot := r.PostForm.Get("https"), r.PostForm.Get("hotspot")
	if (https != "works" && https != "fails" && https != "unknown") ||
		(hotspot != "works" && hotspot != "rejected" && hotspot != "unknown") {
		return "bad-observation"
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	snapshot, found := app.snapshots[slot]
	if !found {
		return "bad-observation"
	}
	snapshot.HTTPS, snapshot.Hotspot = https, hotspot
	app.snapshots[slot] = snapshot
	app.revision[slot]++
	return "saved"
}

func (app *App) snapshotCopy(demo bool) map[Scenario]Snapshot {
	result := make(map[Scenario]Snapshot)
	if demo {
		for _, slot := range []Scenario{WiFi, PPPoE, Offline} {
			https, hotspot := "works", "works"
			switch slot {
			case PPPoE:
				hotspot = "rejected"
			case Offline:
				https, hotspot = "fails", "unknown"
			}
			result[slot] = Snapshot{Report: diagnostic.DemoReport(string(slot)), Source: "Simulated", HTTPS: https, Hotspot: hotspot}
		}
		return result
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	for slot, snapshot := range app.snapshots {
		result[slot] = snapshot
	}
	return result
}

func (app *App) render(w http.ResponseWriter, demo, planView bool, notice string, status int) {
	snapshots := app.snapshotCopy(demo)
	data := view{Base: app.base, Demo: demo, PlanView: planView, Notice: notice}
	if planView {
		data.Plan = previewPlan(snapshots, demo)
	} else {
		data.Comparison = Compare(snapshots)
		data.Slots = []slotView{
			{Key: WiFi, Title: "Wi-Fi upstream", Guide: "Wi-Fi connected, PPPoE disconnected."},
			{Key: PPPoE, Title: "PPPoE upstream", Guide: "PPPoE connected, Wi-Fi radio on with no upstream association."},
			{Key: Offline, Title: "No upstream", Guide: "Disconnect both PPPoE and upstream Wi-Fi."},
		}
		for i := range data.Slots {
			data.Slots[i].Snapshot, data.Slots[i].Loaded = snapshots[data.Slots[i].Key]
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	pageTemplate.Execute(w, data)
}

func scenario(value string) (Scenario, bool) {
	switch Scenario(value) {
	case WiFi, PPPoE, Offline:
		return Scenario(value), true
	default:
		return "", false
	}
}

func noticeText(status string) string {
	switch status {
	case "captured":
		return "Capture saved to this session. Record the host and hotspot observations for this scenario."
	case "capture-busy":
		return "A capture is in progress. Wait for it to finish before capturing another scenario."
	case "requires-windows":
		return "Live capture requires Windows. Import a saved report or open the demonstration."
	case "capture-failed":
		return "Windows diagnostics could not initialize. The previous report is still available."
	case "capture-stale":
		return "This scenario changed while the capture was running. The latest edit was kept."
	case "large-import":
		return diagnostic.ErrReportSize.Error()
	case "bad-import":
		return diagnostic.ErrReportFormat.Error()
	case "imported":
		return "Redacted report imported. Confirm it belongs in the selected scenario."
	case "saved":
		return "Scenario observations saved."
	case "bad-observation":
		return "Load a report and select valid observations."
	case "cleared":
		return "Scenario cleared."
	default:
		return ""
	}
}
