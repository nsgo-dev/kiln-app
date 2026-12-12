package gen

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/nsgo-dev/kiln-app/apps/kiln/internal/assets"
)

const testKey = "sk-test-secret-0123456789"

// tinyPNG is a 4x4 PNG of one colour.
func tinyPNG(t *testing.T, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for i := 0; i < 16; i++ {
		img.Set(i%4, i/4, c)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// fake is a scripted provider: each request is recorded, and handle answers it.
type fake struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	reqs   []recorded
	handle func(w http.ResponseWriter, r *http.Request, body []byte)
}

type recorded struct {
	Method, Path, Auth, ContentType string
	Body                            []byte
}

func newFake(t *testing.T, handle func(w http.ResponseWriter, r *http.Request, body []byte)) *fake {
	f := &fake{t: t, handle: handle}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.reqs = append(f.reqs, recorded{r.Method, r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("Content-Type"), body})
		f.mu.Unlock()
		f.handle(w, r, body)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fake) count(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.reqs {
		if path == "" || r.Path == path {
			n++
		}
	}
	return n
}

// runner returns a runner reaching base with the test key in the environment and a private cache and config.
func runner(t *testing.T, base string, env map[string]string) *Runner {
	keyring.MockInit()
	if env == nil {
		env = map[string]string{}
	}
	env["KILN_OPENAI_API_KEY"] = testKey
	env["KILN_HUNYUAN_API_KEY"] = testKey
	env["KILN_OPENAI_BASE_URL"] = base + "/v1/"
	env["KILN_HUNYUAN_BASE_URL"] = base
	return &Runner{
		Settings:     &Settings{Creds: &assets.Credentials{Getenv: func(k string) string { return env[k] }, ConfigDir: t.TempDir()}, Getenv: func(k string) string { return env[k] }},
		Client:       &Client{HTTP: http.DefaultClient, Sleep: func(context.Context, time.Duration) error { return nil }},
		Cache:        &Cache{Dir: t.TempDir()},
		PollInterval: time.Millisecond,
		Now:          func() time.Time { return time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC) },
	}
}

func b64Response(w http.ResponseWriter, img []byte) {
	w.Header().Set("X-Request-Id", "req-123")
	_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"b64_json": base64.StdEncoding.EncodeToString(img), "revised_prompt": "a red square"}}})
}

func TestImageGenerateCacheAndReuse(t *testing.T) {
	img := tinyPNG(t, color.RGBA{200, 10, 10, 255})
	f := newFake(t, func(w http.ResponseWriter, r *http.Request, body []byte) { b64Response(w, img) })
	r := runner(t, f.srv.URL, nil)
	out := filepath.Join(t.TempDir(), "a.png")
	req := &ImageRequest{Model: "gpt-image-2", Prompt: "a red square", Size: "1024x1024", Quality: "low"}

	res, err := r.Image(context.Background(), req, out)
	if err != nil {
		t.Fatal(err)
	}
	if res.State != StateGenerated || res.RequestID != "req-123" {
		t.Errorf("first run = %+v", res)
	}
	got := f.reqs[0]
	if got.Method != http.MethodPost || got.Path != "/v1/images/generations" || got.Auth != "Bearer "+testKey || got.ContentType != "application/json" {
		t.Errorf("request = %+v", got)
	}
	var body map[string]any
	if err := json.Unmarshal(got.Body, &body); err != nil {
		t.Fatal(err)
	}
	if body["model"] != "gpt-image-2" || body["prompt"] != "a red square" || body["size"] != "1024x1024" || body["quality"] != "low" || body["n"] != float64(1) {
		t.Errorf("body = %v", body)
	}
	if data, _ := os.ReadFile(out); !bytes.Equal(data, img) {
		t.Error("the output is not the returned image")
	}
	p, err := ReadProvenance(out)
	if err != nil || p == nil {
		t.Fatalf("provenance: %v %v", p, err)
	}
	if p.License != assets.Generated || p.Provider != OpenAI || p.Model != "gpt-image-2" || p.Operation != "generate" || p.RequestID != "req-123" || p.RevisedPrompt != "a red square" || p.SHA256 != SHA256Hex(img) || p.Generated != "2026-12-11T09:00:00Z" {
		t.Errorf("provenance = %+v", p)
	}
	side, _ := os.ReadFile(out + ProvenanceSuffix)
	credit, err := os.ReadFile(out + ".import.yaml")
	if err != nil || !strings.Contains(string(credit), assets.GeneratedLicenseRef) {
		t.Errorf("credit sidecar: %v\n%s", err, credit)
	}
	for _, doc := range [][]byte{side, credit} {
		if bytes.Contains(doc, []byte(testKey)) {
			t.Error("a sidecar holds the key")
		}
	}

	// The same request again finds its output in place.
	if res, err := r.Image(context.Background(), req, out); err != nil || res.State != StateReused || f.count("") != 1 {
		t.Errorf("rerun = %+v, %v; %d requests", res, err, f.count(""))
	}
	// Elsewhere, it comes from the cache without the network.
	out2 := filepath.Join(t.TempDir(), "b.png")
	if res, err := r.Image(context.Background(), req, out2); err != nil || res.State != StateCached || f.count("") != 1 {
		t.Errorf("cached = %+v, %v; %d requests", res, err, f.count(""))
	}
	if p2, _ := ReadProvenance(out2); p2 == nil || p2.RequestID != "req-123" {
		t.Errorf("cached provenance = %+v", p2)
	}
	// A changed prompt is a new request.
	req2 := *req
	req2.Prompt = "a blue square"
	if res, err := r.Image(context.Background(), &req2, out); err != nil || res.State != StateGenerated || f.count("") != 2 {
		t.Errorf("new prompt = %+v, %v; %d requests", res, err, f.count(""))
	}
	// -force pays again.
	r.Force = true
	if _, err := r.Image(context.Background(), &req2, out); err != nil || f.count("") != 3 {
		t.Errorf("force: %v; %d requests", err, f.count(""))
	}
}

func TestImageEditMultipart(t *testing.T) {
	img := tinyPNG(t, color.RGBA{10, 200, 10, 255})
	var fields map[string][]string
	var files map[string][]string
	f := newFake(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		r.Body = io.NopCloser(bytes.NewReader(body))
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("multipart: %v", err)
		}
		fields = r.MultipartForm.Value
		files = map[string][]string{}
		for k, fhs := range r.MultipartForm.File {
			for _, fh := range fhs {
				files[k] = append(files[k], fh.Filename)
			}
		}
		b64Response(w, img)
	})
	r := runner(t, f.srv.URL, nil)
	a := NewInput("front.png", "front", tinyPNG(t, color.RGBA{1, 2, 3, 255}))
	b := NewInput("style.png", "reference", tinyPNG(t, color.RGBA{4, 5, 6, 255}))
	req := &ImageRequest{Model: "gpt-image-2", Prompt: "the back view", Size: "1024x1536", Refs: []Input{a, b}}
	out := filepath.Join(t.TempDir(), "back.png")
	if _, err := r.Image(context.Background(), req, out); err != nil {
		t.Fatal(err)
	}
	if got := f.reqs[0]; got.Path != "/v1/images/edits" || !strings.HasPrefix(got.ContentType, "multipart/form-data") {
		t.Errorf("request = %s %s", got.Path, got.ContentType)
	}
	if fields["model"][0] != "gpt-image-2" || fields["prompt"][0] != "the back view" || fields["size"][0] != "1024x1536" {
		t.Errorf("fields = %v", fields)
	}
	if strings.Join(files["image[]"], ",") != "front.png,style.png" {
		t.Errorf("files = %v", files)
	}
	p, _ := ReadProvenance(out)
	if p.Operation != "edit" || len(p.Inputs) != 2 || p.Inputs[0].SHA256 != a.SHA256 || p.Inputs[0].Role != "front" {
		t.Errorf("provenance = %+v", p)
	}
	// One reference goes as a plain image field.
	if parts := editParts(&ImageRequest{Refs: []Input{a}}); parts[len(parts)-1].Name != "image" {
		t.Errorf("single reference field = %q", parts[len(parts)-1].Name)
	}
}

func TestErrorMapping(t *testing.T) {
	var status int
	var retryAfter string
	f := newFake(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		w.Header().Set("X-Request-Id", "req-err")
		if retryAfter != "" {
			w.Header().Set("Retry-After", retryAfter)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"error":{"message":"Incorrect API key provided: sk-...","type":"invalid_request_error","code":"invalid_api_key"}}`))
	})
	r := runner(t, f.srv.URL, nil)
	req := &ImageRequest{Model: "gpt-image-2", Prompt: "x"}
	out := filepath.Join(t.TempDir(), "x.png")

	status = http.StatusUnauthorized
	_, err := r.Image(context.Background(), req, out)
	if !IsAuth(err) || !strings.Contains(err.Error(), "the key was refused (HTTP 401): Incorrect API key") || !strings.Contains(err.Error(), "[invalid_api_key]") || !strings.Contains(err.Error(), "req-err") {
		t.Errorf("401: %v", err)
	}
	if strings.Contains(err.Error(), testKey) {
		t.Error("the error shows the key")
	}
	// A server error after the request was sent may have billed: it is not retried.
	status = http.StatusInternalServerError
	before := f.count("")
	if _, err := r.Image(context.Background(), req, out); err == nil || f.count("")-before != 1 {
		t.Errorf("500: %v after %d requests", err, f.count("")-before)
	}
	// A 429 with Retry-After was refused, so it is retried, a bounded number of times.
	status, retryAfter = http.StatusTooManyRequests, "1"
	before = f.count("")
	if _, err := r.Image(context.Background(), req, out); err == nil || !strings.Contains(err.Error(), "rate limited") || f.count("")-before != maxRateRetries+1 {
		t.Errorf("429: %v after %d requests", err, f.count("")-before)
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("a failed request wrote an output")
	}
}

func TestMissingKey(t *testing.T) {
	r := runner(t, "http://127.0.0.1:1", map[string]string{})
	r.Settings.Getenv = func(string) string { return "" }
	_, err := r.Image(context.Background(), &ImageRequest{Model: "m", Prompt: "p"}, filepath.Join(t.TempDir(), "x.png"))
	if !IsNeedsKey(err) || !strings.Contains(err.Error(), "kiln gen keys set openai") {
		t.Errorf("err = %v", err)
	}
}

// hunyuanFake answers submit with job-1 and query with the scripted states, then serves the result files.
func hunyuanFake(t *testing.T, states []string, glb []byte) *fake {
	var f *fake
	polls := 0
	f = newFake(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		switch r.URL.Path {
		case HunyuanSubmitPath:
			_, _ = w.Write([]byte(`{"id":"job-1","request_id":"rid-submit","object":"3d_job","status":"queued"}`))
		case HunyuanQueryPath:
			var q map[string]string
			_ = json.Unmarshal(body, &q)
			if q["id"] != "job-1" || q["model"] == "" {
				t.Errorf("query body = %s", body)
			}
			st := states[min(polls, len(states)-1)]
			polls++
			resp := map[string]any{"status": st, "request_id": "rid-query"}
			if st == "completed" {
				resp["data"] = []map[string]string{
					{"type": "obj", "url": f.srv.URL + "/files/model.zip?sign=secret"},
					{"type": "glb", "url": f.srv.URL + "/files/model.glb?sign=secret", "preview_image_url": f.srv.URL + "/files/preview.png?sign=secret"},
				}
			}
			if st == "failed" {
				resp["error"] = map[string]any{"code": "FailedOperation", "message": "the image shows no object"}
			}
			_ = json.NewEncoder(w).Encode(resp)
		case "/files/model.glb":
			_, _ = w.Write(glb)
		case "/files/preview.png":
			_, _ = w.Write(tinyPNG(t, color.RGBA{9, 9, 9, 255}))
		default:
			http.NotFound(w, r)
		}
	})
	return f
}

func TestMeshSubmitPollDownload(t *testing.T) {
	glb := []byte("glTF-fake-model")
	f := hunyuanFake(t, []string{"queued", "in_progress", "in_progress", "completed"}, glb)
	r := runner(t, f.srv.URL, nil)
	var uploaded []string
	r.Uploader = &Uploader{Template: "upload {file}", Run: func(ctx context.Context, line string) ([]byte, error) {
		uploaded = append(uploaded, line)
		return []byte("progress...\nhttps://img.example/back.png\n"), nil
	}}
	dir := t.TempDir()
	back := filepath.Join(dir, "back.png")
	backData := tinyPNG(t, color.RGBA{50, 50, 50, 255})
	s := &MeshSpec{Model: "hy-3d-3.1", Front: NewInput("front.png", "front", tinyPNG(t, color.RGBA{1, 1, 1, 255})), EnablePBR: true, FaceCount: 200000, Format: "GLB",
		Views: []MeshView{{Type: "back", File: back, Data: backData}, {Type: "left", URL: "https://img.example/left.png?token=abc"}}}
	out := filepath.Join(dir, "m.glb")
	res, err := r.Mesh(context.Background(), s, out)
	if err != nil {
		t.Fatal(err)
	}
	if res.State != StateGenerated || res.JobID != "job-1" || res.RequestID != "rid-submit" || res.Preview == "" {
		t.Errorf("result = %+v", res)
	}
	if data, _ := os.ReadFile(out); !bytes.Equal(data, glb) {
		t.Error("the output is not the glb file")
	}
	var submit map[string]any
	_ = json.Unmarshal(f.reqs[0].Body, &submit)
	if submit["model"] != "hy-3d-3.1" || submit["enable_pbr"] != true || submit["face_count"] != float64(200000) || submit["result_format"] != "GLB" || submit["image_base64"] != base64.StdEncoding.EncodeToString(s.Front.Data) {
		t.Errorf("submit = %v", submit)
	}
	views, _ := json.Marshal(submit["multi_view_images"])
	if string(views) != `[{"view_image_url":"https://img.example/back.png","view_type":"back"},{"view_image_url":"https://img.example/left.png?token=abc","view_type":"left"}]` {
		t.Errorf("views = %s", views)
	}
	if len(uploaded) != 1 || uploaded[0] != "upload "+shellQuote(back) {
		t.Errorf("uploads = %q", uploaded)
	}
	if n := f.count(HunyuanQueryPath); n != 4 {
		t.Errorf("%d polls, want 4", n)
	}
	p, _ := ReadProvenance(out)
	if p.JobID != "job-1" || p.Operation != "image-to-3d" || len(p.Inputs) != 3 || p.Inputs[1].Name != "back.png" || p.Inputs[1].SHA256 != SHA256Hex(backData) || p.Inputs[2].URL != "https://img.example/left.png" {
		t.Errorf("provenance = %+v", p)
	}
	// The preview is generated too, so it is credited like the model.
	if pp, err := ReadProvenance(res.Preview); err != nil || pp == nil || pp.Operation != "image-to-3d-preview" || pp.JobID != "job-1" {
		t.Errorf("preview provenance = %+v, %v", pp, err)
	}
	if _, err := os.Stat(res.Preview + ".import.yaml"); err != nil {
		t.Errorf("the preview has no credit: %v", err)
	}
	side, _ := os.ReadFile(out + ProvenanceSuffix)
	if bytes.Contains(side, []byte("token=abc")) || bytes.Contains(side, []byte("sign=")) || bytes.Contains(side, []byte(testKey)) {
		t.Errorf("provenance leaks a secret:\n%s", side)
	}
	// Rerun: nothing is uploaded, submitted or polled.
	total := f.count("")
	if res, err := r.Mesh(context.Background(), s, out); err != nil || res.State != StateReused || f.count("") != total || len(uploaded) != 1 {
		t.Errorf("rerun = %+v, %v", res, err)
	}
	// Elsewhere it comes from the cache.
	if res, err := r.Mesh(context.Background(), s, filepath.Join(dir, "copy.glb")); err != nil || res.State != StateCached || f.count("") != total {
		t.Errorf("cached = %+v, %v", res, err)
	}
}

func TestMeshValidatesBeforeUploading(t *testing.T) {
	f := hunyuanFake(t, []string{"completed"}, []byte("glTF"))
	r := runner(t, f.srv.URL, nil)
	var uploaded []string
	r.Uploader = &Uploader{Template: "upload {file}", Run: func(_ context.Context, line string) ([]byte, error) {
		uploaded = append(uploaded, line)
		return []byte("https://img.example/back.png\n"), nil
	}}
	dir := t.TempDir()
	back := MeshView{Type: "back", File: filepath.Join(dir, "back.png"), Data: tinyPNG(t, color.RGBA{50, 50, 50, 255})}
	front := NewInput("front.png", "front", tinyPNG(t, color.RGBA{1, 1, 1, 255}))
	for _, s := range []*MeshSpec{
		{Model: "hy-3d-express", Front: front, Views: []MeshView{back}},
		{Model: "hy-3d-3.1", Front: front, FaceCount: 100, Views: []MeshView{back}},
	} {
		if _, err := r.Mesh(context.Background(), s, filepath.Join(dir, "m.glb")); err == nil {
			t.Errorf("%s with %d faces is accepted", s.Model, s.FaceCount)
		}
	}
	if len(uploaded) != 0 || f.count("") != 0 {
		t.Errorf("a refused request uploaded %q and sent %d requests", uploaded, f.count(""))
	}
}

func TestMeshResumesPendingJob(t *testing.T) {
	glb := []byte("glTF-resumed")
	f := hunyuanFake(t, []string{"queued"}, glb)
	r := runner(t, f.srv.URL, nil)
	ctx, cancel := context.WithCancel(context.Background())
	polls := 0
	r.Client.Sleep = func(context.Context, time.Duration) error {
		if polls++; polls == 2 {
			cancel()
			return context.Canceled
		}
		return nil
	}
	s := &MeshSpec{Model: "hy-3d-3.1", Front: NewInput("front.png", "front", tinyPNG(t, color.RGBA{3, 3, 3, 255})), Format: "GLB"}
	out := filepath.Join(t.TempDir(), "m.glb")
	if _, err := r.Mesh(ctx, s, out); err == nil {
		t.Fatal("an interrupted wait succeeded")
	}
	if f.count(HunyuanSubmitPath) != 1 {
		t.Fatalf("%d submits", f.count(HunyuanSubmitPath))
	}
	// The next run finds the job and waits for it instead of paying again.
	r.Client.Sleep = func(context.Context, time.Duration) error { return nil }
	f.mu.Lock()
	f.handle = hunyuanFake(t, []string{"completed"}, glb).handle
	f.mu.Unlock()
	res, err := r.Mesh(context.Background(), s, out)
	if err != nil {
		t.Fatal(err)
	}
	if f.count(HunyuanSubmitPath) != 1 || res.JobID != "job-1" {
		t.Errorf("resumed with %d submits: %+v", f.count(HunyuanSubmitPath), res)
	}
}

func TestMeshJobFailure(t *testing.T) {
	f := hunyuanFake(t, []string{"queued", "failed"}, nil)
	r := runner(t, f.srv.URL, nil)
	s := &MeshSpec{Model: "hy-3d-3.0", Front: NewInput("front.png", "front", tinyPNG(t, color.RGBA{3, 3, 3, 255})), Format: "GLB"}
	_, err := r.Mesh(context.Background(), s, filepath.Join(t.TempDir(), "m.glb"))
	if err == nil || !strings.Contains(err.Error(), "the image shows no object") || !strings.Contains(err.Error(), "[FailedOperation]") {
		t.Fatalf("err = %v", err)
	}
	// A failed job is forgotten, so the next run submits afresh.
	if r.Cache.PendingJob(MeshKey(f.srv.URL+HunyuanSubmitPath, s), r.now()) != nil {
		t.Error("the failed job is still pending")
	}
}

func TestMeshValidation(t *testing.T) {
	front := NewInput("f.png", "front", []byte("x"))
	for _, tc := range []struct {
		req  MeshRequest
		want string
	}{
		{MeshRequest{Model: "hy-3d-9", Front: front}, "model must be"},
		{MeshRequest{Model: "hy-3d-express", Front: front, Views: []View{{Type: "back", URL: "https://x/b.png"}}}, "takes no multi-view"},
		{MeshRequest{Model: "hy-3d-3.1", Front: front, Views: []View{{Type: "behind", URL: "https://x/b.png"}}}, "Hunyuan views are"},
		{MeshRequest{Model: "hy-3d-3.1", Front: front, Views: []View{{Type: "back", URL: "b.png"}}}, "public http(s) URL"},
		{MeshRequest{Model: "hy-3d-3.1", Front: front, FaceCount: 10}, "face count"},
	} {
		if err := tc.req.Validate(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: %v, want %q", tc.req, err, tc.want)
		}
	}
	// A local view without an uploader is refused before anything is sent.
	r := runner(t, "http://127.0.0.1:1", nil)
	s := &MeshSpec{Model: "hy-3d-3.1", Front: front, Views: []MeshView{{Type: "back", File: "b.png", Data: []byte("b")}}}
	if _, err := r.Mesh(context.Background(), s, filepath.Join(t.TempDir(), "m.glb")); err == nil || !strings.Contains(err.Error(), UploadEnv) {
		t.Errorf("err = %v", err)
	}
	// The dry-run preview shows placeholders and no secrets.
	p, err := r.PreviewMesh(s)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(p)
	if bytes.Contains(raw, []byte(testKey)) || !bytes.Contains(raw, []byte("uploaded-by")) || !bytes.Contains(raw, []byte(HunyuanQueryPath)) {
		t.Errorf("preview = %s", raw)
	}
}

func TestSettings(t *testing.T) {
	keyring.MockInit()
	env := map[string]string{"OPENAI_API_KEY": "sk-fallback-key-1234", "OPENAI_BASE_URL": "https://gw.example/v1/"}
	s := &Settings{Creds: &assets.Credentials{Getenv: func(k string) string { return env[k] }, ConfigDir: t.TempDir()}, Getenv: func(k string) string { return env[k] }}
	p := LookupProvider(OpenAI)
	if k, from := s.Key(p); k != "sk-fallback-key-1234" || from != "env OPENAI_API_KEY" {
		t.Errorf("fallback key = %q from %q", k, from)
	}
	env["KILN_OPENAI_API_KEY"] = "sk-kiln-key-5678"
	if k, _ := s.Key(p); k != "sk-kiln-key-5678" {
		t.Errorf("kiln's variable lost: %q", k)
	}
	if b, from := s.Base(p); b != "https://gw.example" || from != "env OPENAI_BASE_URL" {
		t.Errorf("base = %q from %q", b, from)
	}
	h := LookupProvider(Hunyuan)
	if b, from := s.Base(h); b != "https://tokenhub.tencentmaas.com" || from != "default" {
		t.Errorf("default base = %q from %q", b, from)
	}
	if err := s.SetBase(h, "https://proxy.example/"); err != nil {
		t.Fatal(err)
	}
	if b, from := s.Base(h); b != "https://proxy.example" || from != "config" {
		t.Errorf("configured base = %q from %q", b, from)
	}
	if where, err := s.SetKey(h, "th-stored-key-9999"); err != nil || where != assets.FromKeychain {
		t.Fatalf("set: %q %v", where, err)
	}
	if k, from := s.Key(h); k != "th-stored-key-9999" || from != assets.FromKeychain {
		t.Errorf("stored key = %q from %q", k, from)
	}
	// A provider's key does not collide with an asset library's account.
	if k := s.Creds.Key(Hunyuan); k != "" {
		t.Errorf("the key is stored under the bare provider name")
	}
}

func TestCharacterParseAndPrompts(t *testing.T) {
	c, ds := ParseCharacter("mira.character.yaml", []byte("version: 1\nname: Mira\ndescription: a tide healer\npalette: ['#2b6f9e']\noutfit: [white robe]\navoid: [hats]\n"))
	if len(ds) > 0 {
		t.Fatal(ds)
	}
	if c.Height != DefaultHeight || c.Pose != "a" || strings.Join(c.Views, ",") != "front,back,left,right" || c.Image.Size != DefaultImageSize || c.Image.Quality != DefaultQuality {
		t.Errorf("defaults = %+v", c)
	}
	subject := c.Subject()
	front := ViewPrompt(subject, "front", c.Pose, c.Avoid)
	back := ViewPrompt(subject, "back", c.Pose, c.Avoid)
	for _, want := range []string{"Mira: a tide healer", "Outfit: white robe.", "Colour palette: #2b6f9e.", "A-pose", "plain pure white (#FFFFFF)", "soles of the feet", "hats"} {
		if !strings.Contains(front, want) || !strings.Contains(back, want) {
			t.Errorf("the prompts lack %q", want)
		}
	}
	if !strings.Contains(back, "same character as in the reference image") && !strings.Contains(back, "The same character") || !strings.Contains(back, "seen directly from behind") {
		t.Errorf("back prompt:\n%s", back)
	}
	if ViewPrompt(subject, "front", "a", nil) != ViewPrompt(subject, "front", "a", nil) {
		t.Error("prompts are not deterministic")
	}
	for _, tc := range []struct{ src, want string }{
		{"version: 1\nname: A\ndescription: b\ncolour: red\n", "field colour not found"},
		{"version: 2\nname: A\ndescription: b\n", "version is 2"},
		{"version: 1\ndescription: b\n", "no name"},
		{"version: 1\nname: A\ndescription: b\nviews: [back]\n", "must include front"},
		{"version: 1\nname: A\ndescription: b\nviews: [front, behind]\n", `unknown view "behind"`},
		{"version: 1\nname: A\ndescription: b\nmesh: {model: hy-9}\n", "unknown mesh model"},
	} {
		_, ds := ParseCharacter("c.character.yaml", []byte(tc.src))
		if len(ds) == 0 || !strings.Contains(ds[0].Message, tc.want) {
			t.Errorf("%q: %v, want %q", tc.src, ds, tc.want)
		}
	}
}

func TestTurnaroundEditsFromFront(t *testing.T) {
	front := tinyPNG(t, color.RGBA{100, 0, 0, 255})
	other := tinyPNG(t, color.RGBA{0, 100, 0, 255})
	f := newFake(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		if r.URL.Path == "/v1/images/generations" {
			b64Response(w, front)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}
		fh := r.MultipartForm.File["image"][0]
		ff, _ := fh.Open()
		got, _ := io.ReadAll(ff)
		if !bytes.Equal(got, front) {
			t.Error("an edit does not reference the generated front")
		}
		b64Response(w, other)
	})
	r := runner(t, f.srv.URL, nil)
	dir := t.TempDir()
	tr := &Turnaround{Subject: "Mira: a healer", Views: []string{"back", "left", "front", "right"}, Model: "gpt-image-2", Size: "1024x1536", Quality: "high"}
	outs, err := r.Turnaround(context.Background(), tr, dir)
	if err != nil {
		t.Fatal(err)
	}
	var views []string
	for _, o := range outs {
		views = append(views, o.View)
	}
	if strings.Join(views, ",") != "front,back,left,right" || f.count("/v1/images/generations") != 1 || f.count("/v1/images/edits") != 3 {
		t.Errorf("views %v, requests %+v", views, len(f.reqs))
	}
	// Again: every view is reused.
	if _, err := r.Turnaround(context.Background(), tr, dir); err != nil || f.count("") != 4 {
		t.Errorf("rerun: %v, %d requests", err, f.count(""))
	}
}

func TestRedaction(t *testing.T) {
	if got := RedactURL("https://cos.example/a.glb?sign=abc&t=1"); got != "https://cos.example/a.glb" {
		t.Errorf("RedactURL = %q", got)
	}
	e := redactErr(io.ErrUnexpectedEOF, "")
	if e == "" {
		t.Error("empty")
	}
	if got := redactErr(&os.PathError{Op: "Post", Path: "https://x.example/v1?key=" + testKey, Err: io.EOF}, testKey); strings.Contains(got, testKey) {
		t.Errorf("redactErr leaks: %q", got)
	}
	if NormalizeBase(" https://a.example/v1/ ") != "https://a.example" {
		t.Error("NormalizeBase")
	}
}

func TestAsPNG(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, img, nil); err != nil {
		t.Fatal(err)
	}
	got, err := asPNG("front.png", jpg.Bytes())
	if err != nil || imageExt(got) != ".png" {
		t.Fatalf("asPNG(jpeg) = %s, %v", imageExt(got), err)
	}
	if _, err := png.Decode(bytes.NewReader(got)); err != nil {
		t.Error(err)
	}
	if got, _ := asPNG("front.jpg", jpg.Bytes()); !bytes.Equal(got, jpg.Bytes()) {
		t.Error("asPNG re-encoded an image whose output is not a .png")
	}
	if _, err := asPNG("front.png", []byte("\xff\xd8not a jpeg")); err == nil {
		t.Error("asPNG accepted a broken image")
	}
}

func TestTurnaroundFrontIsStoredAsPNG(t *testing.T) {
	other := tinyPNG(t, color.RGBA{0, 100, 0, 255})
	var sent [][]byte
	var types []string
	f := newFake(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		r.Body = io.NopCloser(bytes.NewReader(body))
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}
		fh := r.MultipartForm.File["image"][0]
		ff, _ := fh.Open()
		data, _ := io.ReadAll(ff)
		sent, types = append(sent, data), append(types, fh.Header.Get("Content-Type"))
		b64Response(w, other)
	})
	r := runner(t, f.srv.URL, nil)
	src := t.TempDir()
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil); err != nil {
		t.Fatal(err)
	}
	frontFile := filepath.Join(src, "front.jpg")
	if err := os.WriteFile(frontFile, jpg.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	// A sidecar left by an earlier generated front must not describe the copied one.
	if err := os.WriteFile(filepath.Join(dir, "front.png"+ProvenanceSuffix), []byte("provider: openai\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tr := &Turnaround{Subject: "Mira", Views: []string{"back"}, Model: "gpt-image-2", Size: "1024x1536", Front: frontFile}
	outs, err := r.Turnaround(context.Background(), tr, dir)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := os.ReadFile(filepath.Join(dir, "front.png"))
	if err != nil || imageExt(stored) != ".png" || outs[0].SHA256 != SHA256Hex(stored) {
		t.Fatalf("front.png is %s (%v), sha %s", imageExt(stored), err, outs[0].SHA256)
	}
	if _, err := os.Stat(filepath.Join(dir, "front.png"+ProvenanceSuffix)); err == nil {
		t.Error("the stale front sidecar is kept")
	}
	if len(sent) != 1 || !bytes.Equal(sent[0], stored) || types[0] != "image/png" {
		t.Errorf("the edit sent %d images of type %v, not the stored PNG", len(sent), types)
	}
}

func TestUploaderQuotesTheFile(t *testing.T) {
	var got string
	u := &Uploader{Template: "up {file} --public", Run: func(_ context.Context, line string) ([]byte, error) {
		got = line
		return []byte("progress\nhttps://host.example/a.png\n"), nil
	}}
	file := filepath.Join("views", "it's back.png")
	url, err := u.Upload(context.Background(), file)
	if err != nil || url != "https://host.example/a.png" {
		t.Fatalf("Upload = %q, %v", url, err)
	}
	want := "up '" + strings.ReplaceAll(file, "'", `'\''`) + "' --public"
	if runtime.GOOS == "windows" {
		want = `up "` + file + `" --public`
	}
	if got != want {
		t.Errorf("command line = %s, want %s", got, want)
	}
	if _, err := (&Uploader{Template: "up"}).Upload(context.Background(), file); err == nil {
		t.Error("a template without {file} is accepted")
	}
}

// The platform's own shell runs the command, and the quoted path reaches the program as one argument, spaces and all.
func TestUploaderRunsTheShell(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my views")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "back.txt")
	if err := os.WriteFile(file, []byte("https://host.example/back.png\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	template := "cat {file}"
	if runtime.GOOS == "windows" {
		template = "type {file}"
	}
	url, err := (&Uploader{Template: template}).Upload(context.Background(), file)
	if err != nil || url != "https://host.example/back.png" {
		t.Errorf("Upload = %q, %v", url, err)
	}
}

func TestDryRunReadsNoKey(t *testing.T) {
	r := runner(t, "http://127.0.0.1:1", nil)
	r.DryRun = true
	o, _ := r.OpenAI(true)
	h, _ := r.Hunyuan(true)
	req := &ImageRequest{Model: "gpt-image-2", Prompt: "x"}
	if o.Key != "" || h.Key != "" || o.Preview(req).Authorization != KeyNotRead {
		t.Errorf("a dry run read the key: %q %q %q", o.Key, h.Key, o.Preview(req).Authorization)
	}
	r.DryRun = false
	if o, _ := r.OpenAI(true); o.Key != testKey || r.ImageRequestKey(req) != ImageKey(o.Endpoint(req), req) {
		t.Error("ImageRequestKey differs from the key Image uses")
	}
}

// TestCharacterSourceAndGame resolves source paths against the character file, which then needs no description, takes its views from source.views, fills the game defaults, lets [] turn a step's list off and points each bad setting at its line.
func TestCharacterSourceAndGame(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"mv.glb", "front.png", "back.png"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(dir, "healer.character.yaml")
	c, ds := ParseCharacter(file, []byte("version: 1\nname: Healer\nsource:\n  mesh: mv.glb\n  views: {front: front.png, back: back.png}\ngame:\n  clips: []\n"))
	if len(ds) > 0 {
		t.Fatal(ds)
	}
	if !c.Local() || c.Source.Mesh != filepath.Join(dir, "mv.glb") || c.Source.Views.Back != filepath.Join(dir, "back.png") {
		t.Errorf("source = %+v", c.Source)
	}
	if strings.Join(c.Views, ",") != "front,back" {
		t.Errorf("views = %v, want the source's", c.Views)
	}
	g := c.Game
	if g.Tris != DefaultGameTris || g.Texture != DefaultGameTexture || g.Look != DefaultGameLook || len(g.LODs) != 3 || strings.Join(g.Chains, ",") != "hair,skirt" || strings.Join(g.Expressions, ",") != "visemes,arkit" || strings.Join(g.Export, ",") != "glb,vrm,usd" || !g.Rigged() || !g.ProjectViews() {
		t.Errorf("game defaults = %+v", g)
	}
	if g.Clips == nil || len(g.Clips) != 0 {
		t.Errorf("clips: [] = %v, want none", g.Clips)
	}
	if !g.ExpressionsDefaulted {
		t.Error("expressions left out are not marked as defaulted, so kiln character would not add vrm to a painted face")
	}
	if c.Parts.Face != nil {
		t.Errorf("parts.face left out = %+v", c.Parts.Face)
	}
	c, ds = ParseCharacter(file, []byte("version: 1\nname: Healer\nsource:\n  mesh: mv.glb\n  views: {front: front.png}\nparts:\n  face: {blush: false}\n"))
	if len(ds) > 0 {
		t.Fatal(ds)
	}
	if f := c.Parts.Face; f == nil || f.Eyes != FaceAuto || f.Brows != FaceAuto || f.Mouth != FaceAuto || f.HasBlush() {
		t.Errorf("parts.face = %+v, want auto eyes, brows and mouth and no blush", f)
	}
	c, ds = ParseCharacter(file, []byte("version: 1\nname: Healer\nsource:\n  mesh: mv.glb\n  views: {front: front.png, back: back.png}\nparts:\n  body: {}\n"))
	if len(ds) > 0 {
		t.Fatal(ds)
	}
	if b := c.Parts.Body; b == nil || b.Template != "anime-female" {
		t.Errorf("parts.body = %+v, want the anime-female template", b)
	}
	hair := "version: 1\nname: Healer\nsource:\n  mesh: mv.glb\n  views: {front: front.png, back: back.png}\nparts:\n  face: {}\n  hair: [{kind: fringe}, {kind: back}]\n"
	c, ds = ParseCharacter(file, []byte(hair))
	if len(ds) > 0 {
		t.Fatal(ds)
	}
	if strings.Join(c.HairKindsOf(), ",") != "fringe,back" || c.Parts.Hair[0].Clumps != FaceAuto || c.Parts.Hair[1].Wave != FaceAuto {
		t.Errorf("parts.hair = %+v, want fringe and back with auto clumps and wave", c.Parts.Hair)
	}
	if strings.Join(c.Game.Chains, ",") != "skirt" {
		t.Errorf("chains with parts.hair = %v, want kiln rig's hair chains dropped for the clumps' own", c.Game.Chains)
	}
	c, ds = ParseCharacter(file, []byte("version: 1\nname: Healer\nsource:\n  mesh: mv.glb\n  views: {front: front.png, back: back.png}\nparts:\n  body: {}\n  outfit: [skirt, boots, generated]\n"))
	if len(ds) > 0 {
		t.Fatal(ds)
	}
	if o := c.Parts.Outfit; len(o) != 3 {
		t.Errorf("parts.outfit = %v, want skirt, boots and generated", o)
	}
	c, ds = ParseCharacter(file, []byte("version: 1\nname: Healer\nsource:\n  mesh: mv.glb\n  views: {front: front.png, back: back.png}\nparts:\n  surface: model\n  body: {}\n  face: {}\n  hair: [{from: mesh}]\ngame: {toonFlat: 0}\n"))
	if len(ds) > 0 {
		t.Fatal(ds)
	}
	if !c.KeepsSurface() || c.Game.ToonFlat == nil || *c.Game.ToonFlat != 0 || strings.Join(c.Game.Chains, ",") != "skirt" {
		t.Errorf("parts.surface model = %+v, game %+v, want the model's surface kept, toonFlat 0 and the hair chains left to parts.hair", c.Parts, c.Game)
	}
	if c, _ := ParseCharacter(file, []byte("version: 1\nname: Healer\nsource:\n  mesh: mv.glb\n  views: {front: front.png, back: back.png}\nparts:\n  body: {}\n")); c.KeepsSurface() || c.Parts.Surface != SurfaceParts {
		t.Errorf("parts.surface defaults to %q, want %q", c.Parts.Surface, SurfaceParts)
	}
	if c, _ := ParseCharacter(file, []byte("version: 1\nname: Healer\nsource: {mesh: mv.glb}\ngame: {expressions: [visemes, arkit]}\n")); c.Game.ExpressionsDefaulted {
		t.Error("expressions given are marked as defaulted")
	}
	for _, tc := range []struct{ src, field string }{
		{"version: 1\nname: A\nsource: {mesh: missing.glb}\n", "source.mesh"},
		{"version: 1\nname: A\nsource:\n  mesh: mv.glb\n  views: {back: back.png}\n", "source.views"},
		{"version: 1\nname: A\n", "description"},
		{"version: 1\nname: A\nsource: {mesh: mv.glb}\ngame: {lods: [1, 0.5, 0.7]}\n", "game.lods"},
		{"version: 1\nname: A\nsource: {mesh: mv.glb}\ngame: {texture: 1000}\n", "game.texture"},
		{"version: 1\nname: A\nsource: {mesh: mv.glb}\ngame: {tris: 10}\n", "game.tris"},
		{"version: 1\nname: A\nsource: {mesh: mv.glb}\ngame: {clips: [walk, dance]}\n", "game.clips"},
		{"version: 1\nname: A\nsource: {mesh: mv.glb}\ngame: {chains: [tail]}\n", "game.chains"},
		{"version: 1\nname: A\nsource: {mesh: mv.glb}\ngame: {expressions: [visemes, visemes]}\n", "game.expressions"},
		{"version: 1\nname: A\nsource: {mesh: mv.glb}\ngame: {export: [fbx]}\n", "game.export"},
		{"version: 1\nname: A\nsource: {mesh: mv.glb}\ngame: {look: noir}\n", "game.look"},
		{"version: 1\nname: A\nsource: {mesh: mv.glb}\ngame: {authors: [Mira, \" \"]}\n", "game.authors"},
		{"version: 1\nname: A\nsource:\n  mesh: mv.glb\n  views: {front: front.png}\nparts:\n  face: {eyes: round}\n", "parts.face.eyes"},
		{"version: 1\nname: A\nsource: {mesh: mv.glb}\nparts:\n  face: {}\n", "parts.face"},
		{"version: 1\nname: A\nsource:\n  mesh: mv.glb\n  views: {front: front.png}\nparts:\n  face: {}\ngame: {rig: false}\n", "parts.face"},
		{"version: 1\nname: A\nsource:\n  mesh: mv.glb\n  views: {front: front.png, back: back.png}\nparts:\n  body: {template: chibi}\n", "parts.body.template"},
		{"version: 1\nname: A\nsource:\n  mesh: mv.glb\n  views: {front: front.png}\nparts:\n  body: {}\n", "parts.body"},
		{"version: 1\nname: A\nsource:\n  mesh: mv.glb\n  views: {front: front.png, back: back.png}\nparts:\n  body: {}\ngame: {rig: false}\n", "parts.body"},
		{"version: 1\nname: A\nsource:\n  mesh: mv.glb\n  views: {front: front.png, back: back.png}\nparts:\n  face: {}\n  hair: [{kind: bun}]\n", "parts.hair[0].kind"},
		{"version: 1\nname: A\nsource:\n  mesh: mv.glb\n  views: {front: front.png, back: back.png}\nparts:\n  face: {}\n  hair: [{kind: side}, {kind: side}]\n", "parts.hair[1].kind"},
		{"version: 1\nname: A\nsource:\n  mesh: mv.glb\n  views: {front: front.png, back: back.png}\nparts:\n  face: {}\n  hair: [{kind: back, clumps: \"6\"}]\n", "parts.hair[0].clumps"},
		{"version: 1\nname: A\nsource:\n  mesh: mv.glb\n  views: {front: front.png}\nparts:\n  face: {}\n  hair: [{kind: back}]\n", "parts.hair"},
		{"version: 1\nname: A\nsource:\n  mesh: mv.glb\n  views: {front: front.png, back: back.png}\nparts:\n  hair: [{kind: back}]\n", "parts.hair"},
		{"version: 1\nname: A\nsource:\n  mesh: mv.glb\n  views: {front: front.png, back: back.png}\nparts:\n  face: {}\n  hair: [{kind: back}]\ngame: {chains: [hair]}\n", "game.chains"},
		{"version: 1\nname: A\nsource:\n  mesh: mv.glb\n  views: {front: front.png, back: back.png}\nparts:\n  outfit: [skirt]\n", "parts.outfit"},
		{"version: 1\nname: A\nsource:\n  mesh: mv.glb\n  views: {front: front.png, back: back.png}\nparts:\n  body: {}\n  outfit: [cape]\n", "parts.outfit"},
		{"version: 1\nname: A\nsource:\n  mesh: mv.glb\n  views: {front: front.png, back: back.png}\nparts:\n  body: {}\n  outfit: [skirt, skirt]\n", "parts.outfit"},
		{"version: 1\nname: A\nsource:\n  mesh: mv.glb\n  views: {front: front.png, back: back.png}\nparts:\n  surface: mesh\n  body: {}\n", "parts.surface"},
		{"version: 1\nname: A\nsource:\n  mesh: mv.glb\n  views: {front: front.png, back: back.png}\nparts:\n  surface: model\n", "parts.surface"},
		{"version: 1\nname: A\nsource:\n  mesh: mv.glb\n  views: {front: front.png, back: back.png}\nparts:\n  surface: model\n  body: {}\n  clothFrom: mesh\n", "parts.surface"},
		{"version: 1\nname: A\nsource:\n  mesh: mv.glb\n  views: {front: front.png, back: back.png}\nparts:\n  surface: model\n  body: {}\n  face: {}\n", "parts.face"},
		{"version: 1\nname: A\nsource:\n  mesh: mv.glb\n  views: {front: front.png, back: back.png}\nparts:\n  surface: model\n  body: {}\n  face: {}\n  hair: [{kind: back}]\n", "parts.hair"},
		{"version: 1\nname: A\nsource: {mesh: mv.glb}\ngame: {toonFlat: 1.5}\n", "game.toonFlat"},
		{"version: 1\nname: A\nsource: {mesh: mv.glb}\ngame: {toonFlat: 0, look: pbr}\n", "game.toonFlat"},
	} {
		_, ds := ParseCharacter(file, []byte(tc.src))
		if len(ds) != 1 || ds[0].Field != tc.field || ds[0].Line == 0 {
			t.Errorf("%q: %+v, want one finding on %s with its line", tc.src, ds, tc.field)
		}
	}
}
