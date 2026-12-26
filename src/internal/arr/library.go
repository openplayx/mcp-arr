package arr

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	Series = "series" // Sonarr
	Movie  = "movie"  // Radarr
)

// Library combines the configured programs. Either may be nil.
type Library struct {
	Sonarr, Radarr *Client
	// MediaRoot is the folder, as Sonarr and Radarr see it, that is shared for
	// watching. File paths are reported relative to it, never absolute.
	MediaRoot string
	Now       func() time.Time
}

func (l *Library) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

func (l *Library) client(kind string) (*Client, error) {
	c, name := l.Sonarr, "Sonarr"
	if kind == Movie {
		c, name = l.Radarr, "Radarr"
	}
	if c == nil {
		return nil, &Error{Code: "not_configured", Message: name + " is not configured on this server.", Status: http.StatusConflict}
	}
	return c, nil
}

// kinds are the configured ones, or just the requested one.
func (l *Library) kinds(kind string) ([]string, error) {
	if kind != "" {
		_, err := l.client(kind)
		return []string{kind}, err
	}
	out := []string{}
	if l.Sonarr != nil {
		out = append(out, Series)
	}
	if l.Radarr != nil {
		out = append(out, Movie)
	}
	return out, nil
}

// item holds the fields used from a series or movie; unused ones stay empty.
type item struct {
	ID               int    `json:"id"`
	Title            string `json:"title"`
	Year             int    `json:"year"`
	Status           string `json:"status"`
	Overview         string `json:"overview"`
	Monitored        bool   `json:"monitored"`
	QualityProfileID int    `json:"qualityProfileId"`
	TvdbID           int    `json:"tvdbId"`
	TmdbID           int    `json:"tmdbId"`
	ImdbID           string `json:"imdbId"`
	Runtime          int    `json:"runtime"`
	HasFile          bool   `json:"hasFile"`
	SizeOnDisk       int64  `json:"sizeOnDisk"`
	AlternateTitles  []struct {
		Title string `json:"title"`
	} `json:"alternateTitles"`
	Statistics *struct {
		SeasonCount      int   `json:"seasonCount"`
		EpisodeFileCount int   `json:"episodeFileCount"`
		EpisodeCount     int   `json:"episodeCount"`
		SizeOnDisk       int64 `json:"sizeOnDisk"`
	} `json:"statistics"`
	MovieFile *file `json:"movieFile"`
}

type file struct {
	ID           int    `json:"id"`
	Path         string `json:"path"`
	Size         int64  `json:"size"`
	SeasonNumber int    `json:"seasonNumber"`
	Quality      struct {
		Quality struct {
			Name string `json:"name"`
		} `json:"quality"`
	} `json:"quality"`
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func (i item) view(kind string) map[string]any {
	v := map[string]any{"kind": kind, "title": i.Title, "year": i.Year, "status": i.Status}
	if i.ID > 0 {
		v["id"], v["monitored"], v["quality_profile_id"] = i.ID, i.Monitored, i.QualityProfileID
	}
	if i.ImdbID != "" {
		v["imdb_id"] = i.ImdbID
	}
	if kind == Series {
		v["tvdb_id"] = i.TvdbID
		if s := i.Statistics; s != nil && i.ID > 0 {
			v["seasons"], v["episodes_available"], v["episodes_wanted"], v["size_bytes"] = s.SeasonCount, s.EpisodeFileCount, s.EpisodeCount, s.SizeOnDisk
		}
	} else {
		v["tmdb_id"] = i.TmdbID
		if i.ID > 0 {
			v["available"], v["size_bytes"] = i.HasFile, i.SizeOnDisk
		}
	}
	return v
}

// complete: everything monitored and aired has a file.
func (i item) complete(kind string) bool {
	if kind == Movie {
		return i.HasFile
	}
	return i.Statistics != nil && i.Statistics.EpisodeFileCount >= i.Statistics.EpisodeCount
}

func (i item) matches(query string) bool {
	if query == "" || strings.Contains(strings.ToLower(i.Title), query) {
		return true
	}
	for _, a := range i.AlternateTitles {
		if strings.Contains(strings.ToLower(a.Title), query) {
			return true
		}
	}
	return false
}

// List searches titles already in the library.
func (l *Library) List(ctx context.Context, kind, query string, limit int) (any, error) {
	kinds, err := l.kinds(kind)
	if err != nil {
		return nil, err
	}
	query = strings.ToLower(strings.TrimSpace(query))
	out := []map[string]any{}
	total := 0
	for _, k := range kinds {
		c, _ := l.client(k)
		var items []item
		if err := c.do(ctx, "GET", "/"+k, nil, nil, &items); err != nil {
			return nil, err
		}
		sort.SliceStable(items, func(a, b int) bool { return items[a].Title < items[b].Title })
		for _, i := range items {
			if !i.matches(query) {
				continue
			}
			total++
			if len(out) < limit {
				v := i.view(k)
				v["complete"] = i.complete(k)
				out = append(out, v)
			}
		}
	}
	return map[string]any{"items": out, "total": total, "truncated": total > len(out)}, nil
}

type episode struct {
	SeriesID      int    `json:"seriesId"`
	SeasonNumber  int    `json:"seasonNumber"`
	EpisodeNumber int    `json:"episodeNumber"`
	Title         string `json:"title"`
	AirDateUTC    string `json:"airDateUtc"`
	HasFile       bool   `json:"hasFile"`
	Series        *item  `json:"series"`
}

func (e episode) view() map[string]any {
	v := map[string]any{"kind": Series, "series_id": e.SeriesID, "season": e.SeasonNumber, "episode": e.EpisodeNumber,
		"episode_title": e.Title, "air_date": e.AirDateUTC, "available": e.HasFile}
	if e.Series != nil {
		v["title"] = e.Series.Title
	}
	return v
}

// Missing lists monitored titles that are out but have no file.
func (l *Library) Missing(ctx context.Context, kind string, limit int) (any, error) {
	kinds, err := l.kinds(kind)
	if err != nil {
		return nil, err
	}
	out, total := []map[string]any{}, 0
	for _, k := range kinds {
		c, _ := l.client(k)
		q := url.Values{"page": {"1"}, "pageSize": {strconv.Itoa(limit)}, "monitored": {"true"}}
		if k == Series {
			q.Set("includeSeries", "true")
			q.Set("sortKey", "episodes.airDateUtc")
			q.Set("sortDirection", "descending")
			var page struct {
				Total   int       `json:"totalRecords"`
				Records []episode `json:"records"`
			}
			if err := c.do(ctx, "GET", "/wanted/missing", q, nil, &page); err != nil {
				return nil, err
			}
			total += page.Total
			for _, e := range page.Records {
				out = append(out, e.view())
			}
			continue
		}
		var page struct {
			Total   int    `json:"totalRecords"`
			Records []item `json:"records"`
		}
		if err := c.do(ctx, "GET", "/wanted/missing", q, nil, &page); err != nil {
			return nil, err
		}
		total += page.Total
		for _, i := range page.Records {
			out = append(out, i.view(k))
		}
	}
	return map[string]any{"items": out, "total": total, "truncated": total > len(out)}, nil
}

// Calendar lists releases from today for the given number of days.
func (l *Library) Calendar(ctx context.Context, kind string, days int) (any, error) {
	kinds, err := l.kinds(kind)
	if err != nil {
		return nil, err
	}
	start := l.now().UTC().Truncate(24 * time.Hour)
	q := url.Values{"start": {start.Format(time.RFC3339)}, "end": {start.AddDate(0, 0, days).Format(time.RFC3339)}}
	const most = 200
	out, truncated := []map[string]any{}, false
	for _, k := range kinds {
		c, _ := l.client(k)
		if k == Series {
			q.Set("includeSeries", "true")
			var list []episode
			if err := c.do(ctx, "GET", "/calendar", q, nil, &list); err != nil {
				return nil, err
			}
			for _, e := range list {
				out = append(out, e.view())
			}
			continue
		}
		q.Del("includeSeries")
		var list []struct {
			item
			InCinemas       string `json:"inCinemas"`
			DigitalRelease  string `json:"digitalRelease"`
			PhysicalRelease string `json:"physicalRelease"`
		}
		if err := c.do(ctx, "GET", "/calendar", q, nil, &list); err != nil {
			return nil, err
		}
		for _, m := range list {
			v := m.view(k)
			for name, date := range map[string]string{"in_cinemas": m.InCinemas, "digital_release": m.DigitalRelease, "physical_release": m.PhysicalRelease} {
				if date != "" {
					v[name] = date
				}
			}
			out = append(out, v)
		}
	}
	if len(out) > most {
		out, truncated = out[:most], true
	}
	return map[string]any{"from": q.Get("start"), "to": q.Get("end"), "items": out, "truncated": truncated}, nil
}

// Queue lists what is being downloaded or imported.
func (l *Library) Queue(ctx context.Context, kind string, limit int) (any, error) {
	kinds, err := l.kinds(kind)
	if err != nil {
		return nil, err
	}
	out, total := []map[string]any{}, 0
	for _, k := range kinds {
		c, _ := l.client(k)
		q := url.Values{"page": {"1"}, "pageSize": {strconv.Itoa(limit)}}
		if k == Series {
			q.Set("includeSeries", "true")
			q.Set("includeEpisode", "true")
		} else {
			q.Set("includeMovie", "true")
		}
		var page struct {
			Total   int `json:"totalRecords"`
			Records []struct {
				Status   string   `json:"status"`
				Tracked  string   `json:"trackedDownloadStatus"`
				State    string   `json:"trackedDownloadState"`
				Size     float64  `json:"size"`
				Left     float64  `json:"sizeleft"`
				Finish   string   `json:"estimatedCompletionTime"`
				Series   *item    `json:"series"`
				Movie    *item    `json:"movie"`
				Episode  *episode `json:"episode"`
				Protocol string   `json:"protocol"`
			} `json:"records"`
		}
		if err := c.do(ctx, "GET", "/queue", q, nil, &page); err != nil {
			return nil, err
		}
		total += page.Total
		for _, r := range page.Records {
			v := map[string]any{"kind": k, "status": r.Status, "health": r.Tracked, "stage": r.State}
			if r.Size > 0 {
				v["size_bytes"], v["progress"] = int64(r.Size), max(0, 1-r.Left/r.Size)
			}
			if r.Finish != "" {
				v["estimated_completion"] = r.Finish
			}
			if r.Series != nil {
				v["title"] = r.Series.Title
			}
			if r.Movie != nil {
				v["title"] = r.Movie.Title
			}
			if r.Episode != nil {
				v["season"], v["episode"], v["episode_title"] = r.Episode.SeasonNumber, r.Episode.EpisodeNumber, r.Episode.Title
			}
			out = append(out, v)
		}
	}
	return map[string]any{"items": out, "total": total, "truncated": total > len(out)}, nil
}

// Lookup finds titles that can be added, from the program's own metadata.
func (l *Library) Lookup(ctx context.Context, kind, query string, limit int) (any, error) {
	c, err := l.client(kind)
	if err != nil {
		return nil, err
	}
	var found []item
	if err := c.do(ctx, "GET", "/"+kind+"/lookup", url.Values{"term": {query}}, nil, &found); err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for _, i := range found {
		if len(out) == limit {
			break
		}
		v := i.view(kind)
		v["in_library"], v["overview"] = i.ID > 0, clip(i.Overview, 300)
		out = append(out, v)
	}
	return map[string]any{"items": out}, nil
}

type profile struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}
type rootFolder struct {
	ID         int    `json:"id"`
	Path       string `json:"path"`
	Accessible bool   `json:"accessible"`
	FreeSpace  int64  `json:"freeSpace"`
}

func (l *Library) choices(ctx context.Context, c *Client) ([]profile, []rootFolder, error) {
	var profiles []profile
	var roots []rootFolder
	if err := c.do(ctx, "GET", "/qualityprofile", nil, nil, &profiles); err != nil {
		return nil, nil, err
	}
	if err := c.do(ctx, "GET", "/rootfolder", nil, nil, &roots); err != nil {
		return nil, nil, err
	}
	return profiles, roots, nil
}

// Status reports each program with the choices add_title needs. Folders are
// identified by id and last name only.
func (l *Library) Status(ctx context.Context) (any, error) {
	apps := []map[string]any{}
	for _, k := range []string{Series, Movie} {
		c, err := l.client(k)
		if err != nil {
			continue
		}
		app := map[string]any{"kind": k, "name": c.Name}
		apps = append(apps, app)
		var system struct {
			Version string `json:"version"`
		}
		err = c.do(ctx, "GET", "/system/status", nil, nil, &system)
		var profiles []profile
		var roots []rootFolder
		if err == nil {
			profiles, roots, err = l.choices(ctx, c)
		}
		if err != nil {
			app["available"] = false
			if e, ok := err.(*Error); ok {
				app["error"] = e
			}
			continue
		}
		folders := []map[string]any{}
		for _, r := range roots {
			folders = append(folders, map[string]any{"id": r.ID, "name": path.Base(strings.ReplaceAll(r.Path, "\\", "/")), "free_bytes": r.FreeSpace, "accessible": r.Accessible})
		}
		list := []map[string]any{}
		for _, p := range profiles {
			list = append(list, map[string]any{"id": p.ID, "name": p.Name})
		}
		app["available"], app["version"], app["quality_profiles"], app["root_folders"] = true, system.Version, list, folders
	}
	return map[string]any{"apps": apps}, nil
}

// relative reports a file below MediaRoot; false when it is not shared.
func (l *Library) relative(full string) (string, bool) {
	root := strings.TrimRight(strings.ReplaceAll(l.MediaRoot, "\\", "/"), "/")
	full = path.Clean(strings.ReplaceAll(full, "\\", "/"))
	if root == "" || !strings.HasPrefix(full, root+"/") {
		return "", false
	}
	return full[len(root)+1:], true
}

// Files lists the finished files of one title.
func (l *Library) Files(ctx context.Context, kind string, id, season, limit int) (any, error) {
	c, err := l.client(kind)
	if err != nil {
		return nil, err
	}
	var files []file
	if kind == Series {
		err = c.do(ctx, "GET", "/episodefile", url.Values{"seriesId": {strconv.Itoa(id)}}, nil, &files)
	} else {
		var movie item
		err = c.do(ctx, "GET", "/movie/"+strconv.Itoa(id), nil, nil, &movie)
		if movie.MovieFile != nil {
			files = append(files, *movie.MovieFile)
		}
	}
	if err != nil {
		return nil, err
	}
	sort.Slice(files, func(a, b int) bool { return files[a].Path < files[b].Path })
	out, total := []map[string]any{}, 0
	for _, f := range files {
		if kind == Series && season >= 0 && f.SeasonNumber != season {
			continue
		}
		total++
		if len(out) >= limit {
			continue
		}
		v := map[string]any{"name": path.Base(strings.ReplaceAll(f.Path, "\\", "/")), "size": f.Size, "quality": f.Quality.Quality.Name}
		if kind == Series {
			v["season"] = f.SeasonNumber
		}
		if rel, ok := l.relative(f.Path); ok {
			v["relative_path"] = rel
		}
		out = append(out, v)
	}
	return map[string]any{"files": out, "total": total, "truncated": total > len(out)}, nil
}

type AddRequest struct {
	Kind             string
	ExternalID       int
	QualityProfileID int
	RootFolderID     int
	Search           bool
}

// Add puts a new title into the library and monitors it.
func (l *Library) Add(ctx context.Context, r AddRequest) (any, error) {
	c, err := l.client(r.Kind)
	if err != nil {
		return nil, err
	}
	profiles, roots, err := l.choices(ctx, c)
	if err != nil {
		return nil, err
	}
	if !hasProfile(profiles, r.QualityProfileID) {
		return nil, Invalid("quality_profile_id: choose one from get_status.")
	}
	folder := ""
	for _, root := range roots {
		if root.ID == r.RootFolderID || r.RootFolderID == 0 && len(roots) == 1 {
			folder = root.Path
		}
	}
	if folder == "" {
		return nil, Invalid("root_folder_id: choose one from get_status.")
	}
	scheme, field := "tvdb", "tvdbId"
	if r.Kind == Movie {
		scheme, field = "tmdb", "tmdbId"
	}
	// The programs expect the complete lookup record back.
	var found []map[string]any
	if err := c.do(ctx, "GET", "/"+r.Kind+"/lookup", url.Values{"term": {fmt.Sprintf("%s:%d", scheme, r.ExternalID)}}, nil, &found); err != nil {
		return nil, err
	}
	var record map[string]any
	for _, f := range found {
		if n, _ := f[field].(float64); int(n) == r.ExternalID {
			record = f
			break
		}
	}
	if record == nil {
		return nil, &Error{Code: "not_found", Message: "No title has this id.", Status: http.StatusNotFound}
	}
	if id, _ := record["id"].(float64); id > 0 {
		return nil, &Error{Code: "already_added", Message: "It is already in the library.", Status: http.StatusConflict}
	}
	record["qualityProfileId"], record["rootFolderPath"], record["monitored"] = r.QualityProfileID, folder, true
	if r.Kind == Series {
		record["seasonFolder"] = true
		record["addOptions"] = map[string]any{"monitor": "all", "searchForMissingEpisodes": r.Search}
	} else {
		record["minimumAvailability"] = "released"
		record["addOptions"] = map[string]any{"monitor": "movieOnly", "searchForMovie": r.Search}
	}
	var added item
	if err := c.do(ctx, "POST", "/"+r.Kind, nil, record, &added); err != nil {
		return nil, err
	}
	return map[string]any{"added": added.view(r.Kind), "search_started": r.Search}, nil
}

func hasProfile(profiles []profile, id int) bool {
	for _, p := range profiles {
		if p.ID == id {
			return true
		}
	}
	return false
}

// Search asks the program to look for releases of a title now, with the
// sources the user configured there. season < 0 means all.
func (l *Library) Search(ctx context.Context, kind string, id, season int) (any, error) {
	c, err := l.client(kind)
	if err != nil {
		return nil, err
	}
	var known item
	if err := c.do(ctx, "GET", "/"+kind+"/"+strconv.Itoa(id), nil, nil, &known); err != nil {
		return nil, err
	}
	command := map[string]any{"name": "SeriesSearch", "seriesId": id}
	if kind == Movie {
		if season >= 0 {
			return nil, Invalid("season: only for series.")
		}
		command = map[string]any{"name": "MoviesSearch", "movieIds": []int{id}}
	} else if season >= 0 {
		command = map[string]any{"name": "SeasonSearch", "seriesId": id, "seasonNumber": season}
	}
	var queued struct {
		Status string `json:"status"`
	}
	if err := c.do(ctx, "POST", "/command", nil, command, &queued); err != nil {
		return nil, err
	}
	return map[string]any{"title": known.Title, "status": queued.Status, "note": "The search runs in the background; list_queue shows what it starts."}, nil
}

// SetQuality changes only the quality profile, through the bulk editor, so
// nothing else about the title is written back.
func (l *Library) SetQuality(ctx context.Context, kind string, id, profileID int) (any, error) {
	c, err := l.client(kind)
	if err != nil {
		return nil, err
	}
	var profiles []profile
	if err := c.do(ctx, "GET", "/qualityprofile", nil, nil, &profiles); err != nil {
		return nil, err
	}
	if !hasProfile(profiles, profileID) {
		return nil, Invalid("quality_profile_id: choose one from get_status.")
	}
	var known item
	if err := c.do(ctx, "GET", "/"+kind+"/"+strconv.Itoa(id), nil, nil, &known); err != nil {
		return nil, err
	}
	ids := "seriesIds"
	if kind == Movie {
		ids = "movieIds"
	}
	if err := c.do(ctx, "PUT", "/"+kind+"/editor", nil, map[string]any{ids: []int{id}, "qualityProfileId": profileID}, nil); err != nil {
		return nil, err
	}
	return map[string]any{"title": known.Title, "previous_quality_profile_id": known.QualityProfileID, "quality_profile_id": profileID}, nil
}
