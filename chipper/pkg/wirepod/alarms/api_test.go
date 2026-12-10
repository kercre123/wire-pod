package alarms

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func call(t *testing.T, r *testRig, method, sub string, body any) (int, map[string]any) {
	t.Helper()
	var rd *bytes.Reader
	ct := ""
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
		ct = "application/json"
	} else {
		rd = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, "/api/alarms/"+sub, rd)
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	rec := httptest.NewRecorder()
	r.eng.ServeAPI(rec, req, sub)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestAPISaveListToggleDelete(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.start()
	code, out := call(t, r, "POST", "save", map[string]any{
		"name": "Work", "enabled": true, "robots": []string{"00112233"},
		"rules": []map[string]any{{"days": []string{"mon", "tue"}, "time": "06:45", "tone": "chime", "message": "Go go"}},
	})
	if code != 200 {
		t.Fatalf("save: %d %v", code, out)
	}
	al := out["alarm"].(map[string]any)
	id := al["id"].(string)
	if al["next_fire_local"] != "Mon Dec 7, 6:45 AM" {
		t.Fatalf("next fire local = %v", al["next_fire_local"])
	}
	code, out = call(t, r, "GET", "list", nil)
	if code != 200 || len(out["alarms"].([]any)) != 1 {
		t.Fatalf("list: %d %v", code, out)
	}
	code, out = call(t, r, "POST", "toggle", map[string]any{"id": id, "enabled": false})
	if code != 200 || out["alarm"].(map[string]any)["enabled"] != false || out["alarm"].(map[string]any)["next_fire"] != nil {
		t.Fatalf("toggle: %d %v", code, out)
	}
	if code, _ = call(t, r, "POST", "delete", map[string]any{"id": id}); code != 200 || len(r.store.Alarms()) != 0 {
		t.Fatalf("delete: %d", code)
	}
	if code, _ = call(t, r, "POST", "delete", map[string]any{"id": id}); code != 404 {
		t.Fatalf("second delete: %d", code)
	}
}

func TestAPIRejectsBadInput(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.start()
	good := map[string]any{"name": "Work", "enabled": true, "rules": []map[string]any{{"days": []string{"mon"}, "time": "06:45"}}}
	cases := map[string]map[string]any{
		"unknown field": {"name": "x", "bogus": 1, "rules": good["rules"]},
		"bad time":      {"name": "x", "rules": []map[string]any{{"days": []string{"mon"}, "time": "99:99"}}},
		"unknown tone":  {"name": "x", "tone": "custom:ghost", "rules": good["rules"]},
		"unknown id":    {"id": "a_00000000", "name": "x", "rules": good["rules"]},
	}
	for name, body := range cases {
		if code, out := call(t, r, "POST", "save", body); code < 400 || out["error"] == nil {
			t.Errorf("%s: %d %v", name, code, out)
		}
	}
	// content type
	req := httptest.NewRequest("POST", "/api/alarms/save", strings.NewReader(`{"name":"x"}`))
	req.Header.Set("Content-Type", "text/plain")
	rec := httptest.NewRecorder()
	r.eng.ServeAPI(rec, req, "save")
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain accepted: %d", rec.Code)
	}
	// method confusion
	if code, _ := call(t, r, "GET", "save", nil); code != 405 {
		t.Errorf("GET save: %d", code)
	}
	if code, _ := call(t, r, "POST", "state", map[string]any{}); code != 405 {
		t.Errorf("POST state: %d", code)
	}
	if code, _ := call(t, r, "GET", "nonsense", nil); code != 404 {
		t.Errorf("unknown endpoint: %d", code)
	}
	if len(r.store.Alarms()) != 0 {
		t.Fatal("a rejected request stored something")
	}
}

func TestAPIDismissSnoozeNeedASelector(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.start()
	if code, _ := call(t, r, "POST", "dismiss", map[string]any{}); code != 400 {
		t.Fatalf("empty dismiss selector must be refused, got %d", code)
	}
	if code, _ := call(t, r, "POST", "snooze", map[string]any{"all": true, "minutes": 99}); code != 400 {
		t.Fatalf("absurd snooze minutes must be refused, got %d", code)
	}
	r.add(weekdayAlarm("Work", "06:45", "00112233"))
	r.settle(31*time.Second, time.Second)
	waitFor(t, "ring", func() bool { return r.prov.ringCount() >= 1 })
	code, out := call(t, r, "POST", "snooze", map[string]any{"robot": "vic:00112233", "minutes": 4})
	if code != 200 || out["snoozed"] != float64(1) || out["minutes"] != float64(4) {
		t.Fatalf("snooze: %d %v", code, out)
	}
	code, out = call(t, r, "GET", "state", nil)
	ss := out["sessions"].([]any)
	if code != 200 || len(ss) != 1 || ss[0].(map[string]any)["state"] != "snoozed" {
		t.Fatalf("state: %d %v", code, out)
	}
	code, out = call(t, r, "POST", "dismiss", map[string]any{"all": true})
	if code != 200 || out["dismissed"] != float64(1) {
		t.Fatalf("dismiss: %d %v", code, out)
	}
}

func TestAPISettingsPauseDismissesAndValidates(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.start()
	r.add(weekdayAlarm("Work", "06:45", "00112233"))
	r.settle(31*time.Second, time.Second)
	waitFor(t, "ring", func() bool { return r.prov.ringCount() >= 1 })
	if code, _ := call(t, r, "POST", "settings", map[string]any{"timezone": "Nowhere/Land", "grace_sec": 600}); code != 400 {
		t.Fatalf("bad timezone: %d", code)
	}
	if code, _ := call(t, r, "POST", "settings", map[string]any{"timezone": "America/Toronto", "grace_sec": 600, "paused": true}); code != 200 {
		t.Fatalf("settings: %d", code)
	}
	waitFor(t, "ring stopped by pause", func() bool { return !r.eng.Active("00112233") })
}

func TestAPIWarnsAboutQuietModeAndMissingRobot(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.prov.quiet["00112233"] = true
	r.start()
	_, out := call(t, r, "POST", "save", map[string]any{"name": "Work", "enabled": true, "robots": []string{"00112233", "44556677"},
		"rules": []map[string]any{{"days": []string{"mon"}, "time": "06:45"}}})
	warns := out["alarm"].(map[string]any)["warnings"].([]any)
	joined := ""
	for _, w := range warns {
		joined += w.(string) + "|"
	}
	if !strings.Contains(joined, "quiet mode") || !strings.Contains(joined, "44556677 is not enrolled") {
		t.Fatalf("warnings: %v", warns)
	}
}

func TestAPITestRingAndToneUploadRoundTrip(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.start()
	code, out := call(t, r, "POST", "test", map[string]any{"robot": "00112233",
		"alarm": map[string]any{"name": "Preview", "enabled": true, "rules": []map[string]any{{"days": []string{"mon"}, "time": "06:45"}}}})
	if code != 200 || out["started"] != true {
		t.Fatalf("test ring: %d %v", code, out)
	}
	waitFor(t, "ring", func() bool { return r.prov.ringCount() == 1 })

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("name", "My Beep")
	fw, _ := mw.CreateFormFile("file", "beep.wav")
	_, _ = fw.Write(buildWAV(1, 1, 16000, 16, sineS16(16000, 880, 1, 1)))
	_ = mw.Close()
	post := func(withHeader bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/alarms/tone_upload", bytes.NewReader(buf.Bytes()))
		req.Header.Set("Content-Type", mw.FormDataContentType())
		if withHeader {
			req.Header.Set(uiHeader, uiHeaderVal)
		}
		rec := httptest.NewRecorder()
		r.eng.ServeAPI(rec, req, "tone_upload")
		return rec
	}
	if rec := post(false); rec.Code != 400 {
		t.Fatalf("upload without the UI header must be refused: %d", rec.Code)
	}
	if rec := post(true); rec.Code != 200 {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body.String())
	}
	req := httptest.NewRequest("GET", "/api/alarms/tone_preview?id=custom:my-beep", nil)
	rec := httptest.NewRecorder()
	r.eng.ServeAPI(rec, req, "tone_preview")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "audio/wav" || !bytes.HasPrefix(rec.Body.Bytes(), []byte("RIFF")) {
		t.Fatalf("preview: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	// a tone in use cannot be deleted
	call(t, r, "POST", "save", map[string]any{"name": "Uses", "enabled": true, "tone": "custom:my-beep",
		"rules": []map[string]any{{"days": []string{"mon"}, "time": "06:45"}}})
	if code, _ = call(t, r, "POST", "tone_delete", map[string]any{"id": "custom:my-beep"}); code != 409 {
		t.Fatalf("deleting a tone in use: %d", code)
	}
}
