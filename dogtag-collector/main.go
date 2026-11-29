package main

import (
	"encoding/json"
	"html/template"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Node struct {
	ID       string    `json:"id"`
	Hostname string    `json:"hostname"`
	Role     string    `json:"role"`
	IPs      string    `json:"ips"`
	Uptime   string    `json:"uptime"`
	Kernel   string    `json:"kernel"`
	LastSeen time.Time `json:"last_seen"`
}

func (n Node) DisplayName() string {
	if n.Hostname != "" {
		return n.Hostname
	}
	return n.ID
}

type Store struct {
	mu        sync.RWMutex
	nodes     map[string]Node
	tags      map[string]string // tag -> nodeID
	nodesFile string
	tagsFile  string
}

func NewStore(nodesPath, tagsPath string) *Store {
	s := &Store{
		nodes:     make(map[string]Node),
		tags:      make(map[string]string),
		nodesFile: nodesPath,
		tagsFile:  tagsPath,
	}
	if data, err := os.ReadFile(nodesPath); err == nil {
		_ = json.Unmarshal(data, &s.nodes)
	}
	if data, err := os.ReadFile(tagsPath); err == nil {
		_ = json.Unmarshal(data, &s.tags)
	}
	return s
}

func (s *Store) Upsert(n Node) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	n.LastSeen = time.Now().UTC()
	s.nodes[n.ID] = n
	return saveJSON(s.nodesFile, s.nodes)
}

func (s *Store) Get(id string) (Node, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n, ok := s.nodes[id]
	return n, ok
}

func (s *Store) All() []Node {
	s.mu.RLock()
	defer s.mu.RUnlock()
	list := make([]Node, 0, len(s.nodes))
	for _, n := range s.nodes {
		list = append(list, n)
	}
	sort.Slice(list, func(i, j int) bool {
		return strings.ToLower(list[i].DisplayName()) < strings.ToLower(list[j].DisplayName())
	})
	return list
}

func (s *Store) GetTag(tag string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	id, ok := s.tags[tag]
	return id, ok
}

func (s *Store) TagForNode(nodeID string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for tag, id := range s.tags {
		if id == nodeID {
			return tag
		}
	}
	return ""
}

func (s *Store) BindTag(tag, nodeID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tags[tag] = nodeID
	return saveJSON(s.tagsFile, s.tags)
}

func (s *Store) UnbindTag(tag string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.tags, tag)
	return saveJSON(s.tagsFile, s.tags)
}

func saveJSON(path string, v any) error {
	_ = os.MkdirAll(filepath.Dir(path), 0755)
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

const nodePageHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Node.DisplayName}} — Dogtag</title>
<style>
  :root { color-scheme: dark; }
  body { font-family: system-ui, -apple-system, sans-serif; background: #0f172a; color: #f8fafc; margin: 0; padding: 20px; }
  .card { max-width: 480px; margin: 0 auto; background: #1e293b; border-radius: 14px; padding: 20px; box-shadow: 0 10px 25px rgba(0,0,0,0.4); }
  .header { display: flex; justify-content: space-between; align-items: center; gap: 10px; border-bottom: 1px solid #334155; padding-bottom: 14px; margin-bottom: 16px; }
  h1 { margin: 0; font-size: 1.5rem; letter-spacing: -0.02em; }
  .badges { display: flex; gap: 6px; align-items: center; }
  .badge { padding: 4px 10px; border-radius: 999px; font-size: 0.78rem; font-weight: 600; }
  .tag { background: #1e3a8a; color: #93c5fd; }
  .online { background: #064e3b; color: #34d399; }
  .stale { background: #7f1d1d; color: #f87171; }
  .row { margin-bottom: 14px; }
  .label { font-size: 0.75rem; text-transform: uppercase; color: #94a3b8; letter-spacing: 0.05em; margin-bottom: 4px; }
  .val { font-size: 1.02rem; font-family: ui-monospace, SFMono-Regular, monospace; word-break: break-all; background: #0f172a; padding: 10px 12px; border-radius: 8px; }
  .role { font-family: system-ui, sans-serif; background: transparent; padding: 0; color: #e2e8f0; }
  .footer { margin-top: 18px; font-size: 0.8rem; color: #64748b; display: flex; justify-content: space-between; align-items: center; }
  a { color: #38bdf8; text-decoration: none; }
  .unlink-form { margin-top: 14px; padding-top: 14px; border-top: 1px solid #334155; text-align: right; }
  .btn-unlink { background: transparent; border: 1px solid #475569; color: #94a3b8; padding: 6px 12px; border-radius: 8px; font-size: 0.8rem; cursor: pointer; }
  .btn-unlink:hover { border-color: #f87171; color: #f87171; }
</style>
</head>
<body>
  <div class="card">
    <div class="header">
      <h1>{{.Node.DisplayName}}</h1>
      <div class="badges">
        {{if .Tag}}<span class="badge tag">#{{.Tag}}</span>{{end}}
        {{if .IsStale}}<span class="badge stale">STALE</span>{{else}}<span class="badge online">ONLINE</span>{{end}}
      </div>
    </div>
    <div class="row">
      <div class="label">Role</div>
      <div class="val role">{{.Node.Role}}</div>
    </div>
    <div class="row">
      <div class="label">IP Addresses</div>
      <div class="val">{{.Node.IPs}}</div>
    </div>
    <div class="row">
      <div class="label">Uptime</div>
      <div class="val">{{.Node.Uptime}}</div>
    </div>
    <div class="row">
      <div class="label">Kernel</div>
      <div class="val">{{.Node.Kernel}}</div>
    </div>
    <div class="row">
      <div class="label">Hardware ID</div>
      <div class="val">{{.Node.ID}}</div>
    </div>
    <div class="footer">
      <span>Seen {{.Ago}} ago</span>
      <a href="/">All Machines</a>
    </div>
    {{if .Tag}}
    <form class="unlink-form" method="POST" action="/t/{{.Tag}}/unbind" onsubmit="return confirm('Unlink tag #{{.Tag}} from {{.Node.DisplayName}}?');">
      <button type="submit" class="btn-unlink">Unlink Tag #{{.Tag}}</button>
    </form>
    {{end}}
  </div>
</body>
</html>`

const claimPageHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Link Tag #{{.Tag}} — Dogtag</title>
<style>
  :root { color-scheme: dark; }
  body { font-family: system-ui, -apple-system, sans-serif; background: #0f172a; color: #f8fafc; margin: 0; padding: 20px; }
  .wrap { max-width: 520px; margin: 0 auto; }
  h1 { font-size: 1.4rem; margin-bottom: 6px; }
  p.sub { color: #94a3b8; margin-top: 0; margin-bottom: 18px; font-size: 0.92rem; }
  form.pick { margin-bottom: 10px; }
  button.item { width: 100%; text-align: left; display: flex; justify-content: space-between; align-items: center; background: #1e293b; border: 1px solid #334155; color: inherit; padding: 14px 16px; border-radius: 10px; cursor: pointer; font: inherit; }
  button.item:hover { border-color: #38bdf8; background: #26354d; }
  .meta { font-size: 0.85rem; color: #94a3b8; margin-top: 2px; }
  .tag-pill { font-size: 0.75rem; background: #334155; color: #cbd5e1; padding: 3px 8px; border-radius: 999px; }
  .footer { margin-top: 18px; font-size: 0.85rem; }
  a { color: #38bdf8; text-decoration: none; }
</style>
</head>
<body>
  <div class="wrap">
    <h1>Link Tag #{{.Tag}}</h1>
    <p class="sub">Tap the machine this sticker is attached to:</p>
    {{range .Items}}
    <form class="pick" method="POST" action="/t/{{$.Tag}}/bind">
      <input type="hidden" name="node_id" value="{{.Node.ID}}">
      <button type="submit" class="item">
        <div>
          <strong>{{.Node.DisplayName}}</strong>
          <div class="meta">{{.Node.IPs}} &middot; {{.Node.ID}}</div>
        </div>
        {{if .ExistingTag}}<span class="tag-pill">Tag #{{.ExistingTag}}</span>{{else}}<span class="tag-pill" style="background:#064e3b;color:#34d399;">Unassigned</span>{{end}}
      </button>
    </form>
    {{else}}
    <p style="color:#94a3b8;">No machines have reported yet. Deploy dogtag-reporter on a machine, then refresh this page.</p>
    {{end}}
    <div class="footer"><a href="/">All Machines</a></div>
  </div>
</body>
</html>`

const indexPageHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>My Machines</title>
<style>
  :root { color-scheme: dark; }
  body { font-family: system-ui, -apple-system, sans-serif; background: #0f172a; color: #f8fafc; margin: 0; padding: 20px; }
  .wrap { max-width: 560px; margin: 0 auto; }
  h1 { font-size: 1.4rem; margin-bottom: 16px; }
  a.item { display: flex; justify-content: space-between; align-items: center; background: #1e293b; padding: 14px 16px; border-radius: 10px; margin-bottom: 10px; text-decoration: none; color: inherit; }
  .title-row { display: flex; align-items: center; gap: 8px; }
  .tag { font-size: 0.72rem; font-weight: 600; background: #1e3a8a; color: #93c5fd; padding: 2px 7px; border-radius: 999px; }
  .meta { font-size: 0.85rem; color: #94a3b8; margin-top: 2px; }
  .dot { width: 10px; height: 10px; border-radius: 50%; flex-shrink: 0; }
  .ok { background: #34d399; }
  .bad { background: #f87171; }
</style>
</head>
<body>
  <div class="wrap">
    <h1>My Machines</h1>
    {{range .}}
    <a class="item" href="{{if .Tag}}/t/{{.Tag}}{{else}}/n/{{.Node.ID}}{{end}}">
      <div>
        <div class="title-row">
          <strong>{{.Node.DisplayName}}</strong>
          {{if .Tag}}<span class="tag">#{{.Tag}}</span>{{end}}
        </div>
        <div class="meta">{{.Node.IPs}} &middot; {{.Ago}} ago</div>
      </div>
      <span class="dot {{if .IsStale}}bad{{else}}ok{{end}}"></span>
    </a>
    {{else}}
    <p style="color:#94a3b8;">No machines have reported yet.</p>
    {{end}}
  </div>
</body>
</html>`

func main() {
	port := envOr("PORT", "8080")
	token := os.Getenv("DOGTAG_API_TOKEN")
	if token == "" {
		token = os.Getenv("API_TOKEN")
	}
	dataFile := envOr("DATA_FILE", "/data/nodes.json")
	tagsFile := envOr("TAGS_FILE", "/data/tags.json")
	staleMins, _ := strconv.Atoi(envOr("STALE_MINUTES", "15"))
	staleThreshold := time.Duration(staleMins) * time.Minute

	store := NewStore(dataFile, tagsFile)
	nodeTmpl := template.Must(template.New("node").Parse(nodePageHTML))
	claimTmpl := template.Must(template.New("claim").Parse(claimPageHTML))
	indexTmpl := template.Must(template.New("index").Parse(indexPageHTML))

	mux := http.NewServeMux()

	mux.HandleFunc("POST /api/report", func(w http.ResponseWriter, r *http.Request) {
		if token != "" {
			auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if auth != token {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
		}
		var n Node
		if err := json.NewDecoder(r.Body).Decode(&n); err != nil || n.ID == "" {
			http.Error(w, "invalid payload", http.StatusBadRequest)
			return
		}
		if err := store.Upsert(n); err != nil {
			http.Error(w, "storage error", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	renderNode := func(w http.ResponseWriter, n Node, tag string) {
		ago := time.Since(n.LastSeen).Round(time.Second)
		data := struct {
			Node    Node
			Tag     string
			IsStale bool
			Ago     string
		}{n, tag, ago > staleThreshold, ago.String()}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = nodeTmpl.Execute(w, data)
	}

	mux.HandleFunc("GET /n/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		n, ok := store.Get(id)
		if !ok {
			http.Error(w, "machine not found", http.StatusNotFound)
			return
		}
		renderNode(w, n, store.TagForNode(id))
	})

	mux.HandleFunc("GET /t/{tag}", func(w http.ResponseWriter, r *http.Request) {
		tag := r.PathValue("tag")
		if nodeID, ok := store.GetTag(tag); ok {
			if n, found := store.Get(nodeID); found {
				renderNode(w, n, tag)
				return
			}
		}
		type pickItem struct {
			Node        Node
			ExistingTag string
		}
		all := store.All()
		items := make([]pickItem, 0, len(all))
		for _, n := range all {
			items = append(items, pickItem{Node: n, ExistingTag: store.TagForNode(n.ID)})
		}
		data := struct {
			Tag   string
			Items []pickItem
		}{tag, items}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = claimTmpl.Execute(w, data)
	})

	mux.HandleFunc("POST /t/{tag}/bind", func(w http.ResponseWriter, r *http.Request) {
		tag := r.PathValue("tag")
		nodeID := r.FormValue("node_id")
		if nodeID == "" {
			http.Error(w, "missing node_id", http.StatusBadRequest)
			return
		}
		if err := store.BindTag(tag, nodeID); err != nil {
			http.Error(w, "storage error", http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/t/"+tag, http.StatusSeeOther)
	})

	mux.HandleFunc("POST /t/{tag}/unbind", func(w http.ResponseWriter, r *http.Request) {
		tag := r.PathValue("tag")
		if err := store.UnbindTag(tag); err != nil {
			http.Error(w, "storage error", http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/t/"+tag, http.StatusSeeOther)
	})

	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		type view struct {
			Node    Node
			Tag     string
			IsStale bool
			Ago     string
		}
		all := store.All()
		items := make([]view, 0, len(all))
		for _, n := range all {
			ago := time.Since(n.LastSeen).Round(time.Second)
			items = append(items, view{n, store.TagForNode(n.ID), ago > staleThreshold, ago.String()})
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = indexTmpl.Execute(w, items)
	})

	log.Printf("Listening on :%s (nodes: %s, tags: %s)", port, dataFile, tagsFile)
	log.Fatal(http.ListenAndServe(":"+port, mux))
}

func envOr(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}
