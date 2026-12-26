package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/openplayx/mcp-arr/src/internal/arr"
)

const key, token = "upstream-secret-key", "test-token-0123456789"

type fake struct {
	mu     sync.Mutex
	writes []string
	routes map[string]string
	status int
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Api-Key") != key || strings.Contains(r.URL.String(), key) {
		w.WriteHeader(401)
		return
	}
	if f.status != 0 {
		w.WriteHeader(f.status)
		io.WriteString(w, `[{"propertyName":"RootFolderPath","errorMessage":"/private/place is bad"}]`)
		return
	}
	if r.Method != "GET" {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.writes = append(f.writes, r.Method+" "+r.URL.Path+" "+string(body))
		f.mu.Unlock()
		io.WriteString(w, `{"id":9,"title":"New","status":"queued"}`)
		return
	}
	body, ok := f.routes[strings.TrimPrefix(r.URL.Path, "/base/api/v3")]
	if !ok {
		w.WriteHeader(404)
		return
	}
	io.WriteString(w, body)
}

type env struct {
	t       *testing.T
	url     string
	logs    *bytes.Buffer
	sonarr  *fake
	radarr  *fake
	library *arr.Library
}

func setup(t *testing.T) *env {
	common := map[string]string{
		"/system/status":  `{"version":"4.0"}`,
		"/qualityprofile": `[{"id":1,"name":"Any"},{"id":4,"name":"HD-1080p"}]`,
		"/rootfolder":     `[{"id":2,"path":"/data/media/library","accessible":true,"freeSpace":100}]`,
	}
	with := func(extra map[string]string) *fake {
		for k, v := range common {
			extra[k] = v
		}
		return &fake{routes: extra}
	}
	e := &env{t: t, logs: &bytes.Buffer{}}
	e.sonarr = with(map[string]string{
		"/series":         `[{"id":1,"title":"Pioneer One","year":2010,"tvdbId":170551,"monitored":true,"alternateTitles":[{"title":"先锋一号"}],"statistics":{"seasonCount":1,"episodeFileCount":5,"episodeCount":6}}]`,
		"/series/1":       `{"id":1,"title":"Pioneer One","qualityProfileId":1}`,
		"/series/lookup":  `[{"title":"New","tvdbId":77,"overview":"o","images":[{"url":"x"}],"seasons":[{"seasonNumber":1}]}]`,
		"/wanted/missing": `{"totalRecords":3,"records":[{"seriesId":1,"seasonNumber":1,"episodeNumber":6,"title":"War","series":{"title":"Pioneer One"}}]}`,
		"/calendar":       `[{"seriesId":1,"seasonNumber":2,"episodeNumber":1,"title":"Next"}]`,
		"/queue":          `{"totalRecords":1,"records":[{"status":"downloading","size":100,"sizeleft":25,"series":{"title":"Pioneer One"},"outputPath":"/data/private"}]}`,
		"/episodefile":    `[{"path":"/data/media/library/Pioneer One/S01E01.mkv","size":7,"seasonNumber":1},{"path":"/elsewhere/S02E01.mkv","size":7,"seasonNumber":2}]`,
	})
	e.radarr = with(map[string]string{
		"/movie":        `[{"id":3,"title":"Sintel","year":2010,"tmdbId":45745,"hasFile":true}]`,
		"/movie/3":      `{"id":3,"title":"Sintel","qualityProfileId":1,"movieFile":{"path":"/data/media/library/Sintel/Sintel.mkv","size":9}}`,
		"/movie/lookup": `[{"id":3,"title":"Sintel","tmdbId":45745}]`,
	})
	client := func(name string, f *fake) *arr.Client {
		upstream := httptest.NewServer(f)
		t.Cleanup(upstream.Close)
		c, err := arr.NewClient(name, upstream.URL+"/base/", key)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	e.library = &arr.Library{Sonarr: client("Sonarr", e.sonarr), Radarr: client("Radarr", e.radarr), MediaRoot: "/data/media/"}
	srv := httptest.NewServer(New(e.library, token, "test", slog.New(slog.NewTextHandler(e.logs, nil))))
	t.Cleanup(srv.Close)
	e.url = srv.URL + "/mcp"
	return e
}

func (e *env) post(auth, body string) (int, map[string]any) {
	e.t.Helper()
	req, _ := http.NewRequest("POST", e.url, strings.NewReader(body))
	req.Header.Set("Authorization", auth)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

// call returns the structured result as JSON text and the error code.
func (e *env) call(name, arguments string) (string, string) {
	e.t.Helper()
	_, out := e.post("Bearer "+token, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+name+`","arguments":`+arguments+`}}`)
	r, ok := out["result"].(map[string]any)
	if !ok {
		e.t.Fatal(name, out)
	}
	raw, _ := json.Marshal(r["structuredContent"])
	if r["isError"] == true {
		return string(raw), r["structuredContent"].(map[string]any)["error"].(map[string]any)["code"].(string)
	}
	return string(raw), ""
}

func TestHandshake(t *testing.T) {
	e := setup(t)
	if status, _ := e.post("Bearer wrong", `{}`); status != 401 {
		t.Fatal(status)
	}
	_, out := e.post("Bearer "+token, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`)
	raw, _ := json.Marshal(out)
	if !strings.Contains(string(raw), `"openplayx.com/categories":["download"]`) || !strings.Contains(string(raw), `"protocolVersion":"2025-06-18"`) {
		t.Fatal(string(raw))
	}
	if status, _ := e.post("Bearer "+token, `{"jsonrpc":"2.0","method":"notifications/initialized"}`); status != 202 {
		t.Fatal(status)
	}
	_, out = e.post("Bearer "+token, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	for _, raw := range out["result"].(map[string]any)["tools"].([]any) {
		tool := raw.(map[string]any)
		writes := map[string]bool{"add_title": true, "search_releases": true, "set_quality_profile": true}[tool["name"].(string)]
		if tool["annotations"].(map[string]any)["readOnlyHint"] == writes {
			t.Error("wrong readOnlyHint", tool["name"])
		}
		if strings.Contains(tool["name"].(string), "delete") || strings.Contains(tool["name"].(string), "remove") {
			t.Error("deletion must not be offered")
		}
	}
}

func TestReads(t *testing.T) {
	e := setup(t)
	for _, c := range []struct {
		tool, args string
		want, not  []string
	}{
		{"get_status", `{}`, []string{`"HD-1080p"`, `"name":"library"`, `"Radarr"`}, []string{"/data/media"}},
		{"list_library", `{}`, []string{"Pioneer One", "Sintel", `"complete":false`, `"complete":true`}, nil},
		{"list_library", `{"query":"先锋"}`, []string{"Pioneer One"}, []string{"Sintel"}},
		{"list_library", `{"kind":"movie"}`, []string{"Sintel"}, []string{"Pioneer"}},
		{"list_missing", `{"kind":"series"}`, []string{"War", `"total":3`, `"truncated":true`}, nil},
		{"get_calendar", `{"kind":"series","days":3}`, []string{"Next"}, nil},
		{"list_queue", `{"kind":"series"}`, []string{`"progress":0.75`}, []string{"private"}},
		{"list_files", `{"kind":"series","id":1}`, []string{`"relative_path":"library/Pioneer One/S01E01.mkv"`, "S02E01"}, []string{"elsewhere", "/data"}},
		{"list_files", `{"kind":"series","id":1,"season":1}`, []string{"S01E01"}, []string{"S02E01"}},
		{"list_files", `{"kind":"movie","id":3}`, []string{`"relative_path":"library/Sintel/Sintel.mkv"`}, nil},
		{"find_new_title", `{"kind":"movie","query":"sintel"}`, []string{`"in_library":true`, `"tmdb_id":45745`}, nil},
	} {
		out, code := e.call(c.tool, c.args)
		if code != "" {
			t.Errorf("%s %s: %s", c.tool, c.args, out)
		}
		for _, w := range c.want {
			if !strings.Contains(out, w) {
				t.Errorf("%s %s: no %s in %s", c.tool, c.args, w, out)
			}
		}
		for _, n := range c.not {
			if strings.Contains(out, n) {
				t.Errorf("%s %s: leaked %s in %s", c.tool, c.args, n, out)
			}
		}
	}
	if len(e.sonarr.writes)+len(e.radarr.writes) != 0 {
		t.Fatal("a read-only tool wrote")
	}
}

func TestWrites(t *testing.T) {
	e := setup(t)
	if out, code := e.call("add_title", `{"kind":"series","external_id":77,"quality_profile_id":4}`); code != "" {
		t.Fatal(out)
	}
	add := e.sonarr.writes[0]
	for _, want := range []string{"POST /base/api/v3/series ", `"rootFolderPath":"/data/media/library"`, `"qualityProfileId":4`, `"searchForMissingEpisodes":false`, `"images"`, `"seasons"`} {
		if !strings.Contains(add, want) {
			t.Error("missing", want, "in", add)
		}
	}
	if _, code := e.call("search_releases", `{"kind":"series","id":1,"season":1}`); code != "" || !strings.Contains(e.sonarr.writes[1], `"SeasonSearch"`) {
		t.Error(e.sonarr.writes)
	}
	if _, code := e.call("set_quality_profile", `{"kind":"movie","id":3,"quality_profile_id":4}`); code != "" || e.radarr.writes[0] != `PUT /base/api/v3/movie/editor {"movieIds":[3],"qualityProfileId":4}` {
		t.Error(e.radarr.writes)
	}
	before := len(e.sonarr.writes) + len(e.radarr.writes)
	for _, c := range [][3]string{
		{"add_title", `{"kind":"movie","external_id":45745,"quality_profile_id":4}`, "already_added"},
		{"add_title", `{"kind":"series","external_id":78,"quality_profile_id":4}`, "not_found"},
		{"add_title", `{"kind":"series","external_id":77,"quality_profile_id":99}`, "invalid_request"},
		{"add_title", `{"kind":"series","external_id":77,"quality_profile_id":4,"root_folder_id":9}`, "invalid_request"},
		{"add_title", `{"kind":"series","external_id":77}`, "invalid_request"},
		{"search_releases", `{"kind":"movie","id":3,"season":1}`, "invalid_request"},
		{"search_releases", `{"kind":"movie","id":404}`, "not_found"},
		{"set_quality_profile", `{"kind":"movie","id":3,"quality_profile_id":99}`, "invalid_request"},
		{"list_files", `{"kind":"series","id":"1/../../x"}`, "invalid_request"},
		{"list_library", `{"kind":"music"}`, "invalid_request"},
		{"list_library", `{"path":"/"}`, "invalid_request"},
		{"list_library", `{"limit":101}`, "invalid_request"},
	} {
		if out, code := e.call(c[0], c[1]); code != c[2] {
			t.Errorf("%s %s: %s", c[0], c[1], out)
		}
	}
	if len(e.sonarr.writes)+len(e.radarr.writes) != before {
		t.Error("a rejected call wrote")
	}
}

func TestUpstreamFailuresAndPrivacy(t *testing.T) {
	e := setup(t)
	for status, want := range map[int]string{401: "upstream_unauthorized", 400: "upstream_rejected", 302: "upstream_error", 500: "upstream_error"} {
		e.sonarr.status = status
		out, code := e.call("list_library", `{"kind":"series","query":"private title"}`)
		if code != want || strings.Contains(out, "/private/place") {
			t.Errorf("%d: %s", status, out)
		}
	}
	// One broken program does not hide the other.
	if out, code := e.call("get_status", `{}`); code != "" || !strings.Contains(out, `"available":true`) || !strings.Contains(out, `"available":false`) {
		t.Error(out)
	}
	e.library.Radarr = nil
	if _, code := e.call("list_library", `{"kind":"movie"}`); code != "not_configured" {
		t.Error(code)
	}
	for _, private := range []string{key, token, "private title"} {
		if strings.Contains(e.logs.String(), private) {
			t.Error("logged", private)
		}
	}
	for _, bad := range []string{"", "ftp://x", "http://u:p@x", "http://x?apikey=1"} {
		if _, err := arr.NewClient("Sonarr", bad, key); err == nil {
			t.Error("accepted", bad)
		}
	}
}
