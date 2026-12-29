package wizard

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/dboycht/pppoe-hotspot/internal/diagnostic"
)

func testApp(t *testing.T, capture func() (diagnostic.Report, error)) *App {
	t.Helper()
	app, err := New("127.0.0.1:54321", capture, nil)
	if err != nil {
		t.Fatal(err)
	}
	return app
}

func request(app *App, method, path string) *http.Request {
	return httptest.NewRequest(method, "http://"+app.host+app.base+path, nil)
}

func serve(app *App, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	return w
}

func upload(t *testing.T, app *App, slot, filename string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("report", filename)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(data)
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "http://"+app.host+app.base+"/import?slot="+slot, &body)
	r.Header.Set("Content-Type", form.FormDataContentType())
	return serve(app, r)
}

func TestWizardImportCompareAndExport(t *testing.T) {
	app := testApp(t, func() (diagnostic.Report, error) { return diagnostic.Report{}, diagnostic.ErrWindowsRequired })
	for _, slot := range []Scenario{WiFi, PPPoE, Offline} {
		data, err := json.Marshal(diagnostic.DemoReport(string(slot)))
		if err != nil {
			t.Fatal(err)
		}
		w := upload(t, app, string(slot), "PRIVATE_FILENAME.json", data)
		if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "status=imported") {
			t.Fatalf("upload %s: %d %q", slot, w.Code, w.Header().Get("Location"))
		}
	}
	values := url.Values{"https": {"works"}, "hotspot": {"rejected"}}
	r := httptest.NewRequest(http.MethodPost, "http://"+app.host+app.base+"/observe?slot=pppoe", strings.NewReader(values.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := serve(app, r)
	if !strings.Contains(w.Header().Get("Location"), "status=saved") {
		t.Fatalf("record observation: %d %q", w.Code, w.Header().Get("Location"))
	}
	w = serve(app, request(app, http.MethodGet, "/"))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Scenario comparison") ||
		!strings.Contains(w.Body.String(), "Simulated comparison") || strings.Contains(w.Body.String(), "PRIVATE_FILENAME") ||
		strings.Contains(w.Body.String(), "ZgotmplZ") {
		t.Fatalf("report UI incomplete or leaked input: HTTP %d", w.Code)
	}
	w = serve(app, request(app, http.MethodGet, "/plan"))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Manual network change") ||
		!strings.Contains(w.Body.String(), "Rollback") {
		t.Fatalf("plan preview incomplete: HTTP %d", w.Code)
	}
	w = serve(app, request(app, http.MethodGet, "/plan.txt"))
	if w.Header().Get("Content-Disposition") != `attachment; filename="pppoe-experiment-plan.txt"` ||
		!strings.Contains(w.Body.String(), "Restore:") || !strings.Contains(w.Body.String(), "simulated evidence") {
		t.Fatal("plan export lacks rollback or simulation provenance")
	}
	w = serve(app, request(app, http.MethodGet, "/report.json?slot=pppoe"))
	if _, err := diagnostic.Import(w.Body); err != nil {
		t.Fatalf("report round trip: %v", err)
	}
	for _, path := range []string{"/winrt-preflight.ps1", "/sharing-preflight.ps1"} {
		w = serve(app, request(app, http.MethodGet, path))
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "ConvertTo-Json") {
			t.Fatalf("script download failed: %s", path)
		}
	}
}

func TestWizardLoopbackSessionAndSafeFallback(t *testing.T) {
	captures := 0
	app := testApp(t, func() (diagnostic.Report, error) {
		captures++
		return diagnostic.Report{}, diagnostic.ErrWindowsRequired
	})
	r := request(app, http.MethodPost, "/capture?slot=pppoe")
	r.Header.Set("Origin", "https://example.com")
	if w := serve(app, r); w.Code != http.StatusForbidden || captures != 0 {
		t.Fatalf("foreign origin response=%d capture count=%d", w.Code, captures)
	}
	r = request(app, http.MethodGet, "/")
	r.Host = "example.com"
	if w := serve(app, r); w.Code != http.StatusNotFound {
		t.Fatalf("foreign host response=%d", w.Code)
	}
	r = httptest.NewRequest(http.MethodGet, "http://"+app.host+"/", nil)
	if w := serve(app, r); w.Code != http.StatusNotFound {
		t.Fatalf("root without session token response=%d", w.Code)
	}
	w := serve(app, request(app, http.MethodPost, "/capture?slot=pppoe"))
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "status=requires-windows") {
		t.Fatalf("non-Windows capture: %d %q", w.Code, w.Header().Get("Location"))
	}
	w = serve(app, request(app, http.MethodGet, "/?demo=1"))
	if !strings.Contains(w.Body.String(), "Demonstration uses simulated reports") || len(app.snapshotCopy(false)) != 0 {
		t.Fatal("demonstration did not remain separate from the real session")
	}
}

func TestCaptureDoesNotReplaceNewerSlotEdit(t *testing.T) {
	started, unblock := make(chan struct{}), make(chan struct{})
	app := testApp(t, func() (diagnostic.Report, error) {
		close(started)
		<-unblock
		return diagnostic.DemoReport("pppoe"), nil
	})
	done := make(chan string, 1)
	go func() { done <- app.captureSlot(PPPoE) }()
	<-started
	if status := app.captureSlot(WiFi); status != "capture-busy" {
		t.Errorf("concurrent capture got %q", status)
	}
	w := serve(app, request(app, http.MethodPost, "/clear?slot=pppoe"))
	if !strings.Contains(w.Header().Get("Location"), "status=cleared") {
		t.Errorf("clear got %d, %q", w.Code, w.Header().Get("Location"))
	}
	close(unblock)
	if status := <-done; status != "capture-stale" || len(app.snapshotCopy(false)) != 0 {
		t.Fatalf("old capture survived explicit clear: %q", status)
	}
}
